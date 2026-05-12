package directives

import (
	"context"
	"reflect"
	"runtime"
	"sync"
	"time"

	"github.com/goravel/framework/contracts/database/orm"
)

type belongsToBatchLoader struct {
	orm        orm.Orm
	relation   Relation
	config     relationConfig
	resultType reflect.Type

	mu        sync.Mutex
	scheduled bool
	pending   []batchRequest
}

func newBelongsToBatchLoader(orm orm.Orm, relation Relation, config relationConfig, resultType reflect.Type) *belongsToBatchLoader {
	return &belongsToBatchLoader{
		orm:        orm,
		relation:   relation,
		config:     config,
		resultType: resultType,
	}
}

func (loader *belongsToBatchLoader) Load(ctx context.Context, parent any) (any, error) {
	foreignValue := resolveFieldValue(parent, loader.relation.ForeignKey)
	if foreignValue == nil {
		return nil, nil
	}

	expected, strictExpected := expectedBatchSize(ctx)

	request := batchRequest{
		ctx:            ctx,
		key:            valueKey(foreignValue),
		value:          foreignValue,
		expected:       expected,
		strictExpected: strictExpected,
		ch:             make(chan batchResult, 1),
	}

	loader.mu.Lock()
	loader.pending = append(loader.pending, request)
	if !loader.scheduled {
		loader.scheduled = true
		if loader.config.batchWait > 0 {
			time.AfterFunc(loader.config.batchWait, loader.dispatchLoop)
		} else {
			go loader.dispatchLoop()
		}
	}
	loader.mu.Unlock()

	select {
	case result := <-request.ch:
		return result.value, result.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (loader *belongsToBatchLoader) dispatchLoop() {
	const stableRoundsBeforeDispatch = 4

	stableRounds := 0
	prevPending := -1

	for {
		loader.mu.Lock()
		pendingCount := len(loader.pending)
		if pendingCount == 0 {
			loader.scheduled = false
			loader.mu.Unlock()
			return
		}
		maxExpected, strictExpected := maxExpectedBatchSize(loader.pending)

		if pendingCount == prevPending {
			stableRounds++
		} else {
			stableRounds = 0
			prevPending = pendingCount
		}

		if maxExpected <= 0 && stableRounds < stableRoundsBeforeDispatch {
			loader.mu.Unlock()
			runtime.Gosched()
			continue
		}

		if maxExpected > 0 && pendingCount < maxExpected {
			if strictExpected || stableRounds < stableRoundsBeforeDispatch {
				loader.mu.Unlock()
				runtime.Gosched()
				continue
			}
		}

		requests := loader.pending
		loader.pending = nil
		loader.mu.Unlock()

		loader.dispatch(requests)
		stableRounds = 0
		prevPending = -1
		runtime.Gosched()
	}
}

func (loader *belongsToBatchLoader) dispatch(requests []batchRequest) {
	if len(requests) == 0 {
		return
	}

	if loader.resultType == nil {
		loader.dispatchMaps(requests)
		return
	}

	values := uniqueValues(requests)
	sliceType := reflect.SliceOf(loader.resultType)
	dest := reflect.New(sliceType)
	query := loader.orm.Query().Table(loader.relation.Table)
	query = loader.config.applyModifiers(requests[0].ctx, query, loader.relation)
	query = query.WhereIn(loader.relation.OwnerKey, values)

	if err := query.Get(dest.Interface()); err != nil {
		loader.rejectAll(requests, err)
		return
	}

	grouped := map[string]reflect.Value{}
	records := dest.Elem()
	for i := 0; i < records.Len(); i++ {
		record := records.Index(i)
		ownerValue := resolveFieldValue(record.Interface(), loader.relation.OwnerKey)
		if ownerValue == nil {
			continue
		}
		grouped[valueKey(ownerValue)] = record
	}

	for _, request := range requests {
		if record, ok := grouped[request.key]; ok {
			request.ch <- batchResult{value: record.Interface()}
			continue
		}
		request.ch <- batchResult{}
	}
}

func (loader *belongsToBatchLoader) dispatchMaps(requests []batchRequest) {
	values := uniqueValues(requests)
	var records []map[string]any
	query := loader.orm.Query().Table(loader.relation.Table)
	query = loader.config.applyModifiers(requests[0].ctx, query, loader.relation)
	query = query.WhereIn(loader.relation.OwnerKey, values)

	if err := query.Get(&records); err != nil {
		loader.rejectAll(requests, err)
		return
	}

	grouped := map[string]map[string]any{}
	for _, record := range records {
		ownerValue, ok := record[loader.relation.OwnerKey]
		if !ok {
			continue
		}
		grouped[valueKey(ownerValue)] = record
	}

	for _, request := range requests {
		request.ch <- batchResult{value: grouped[request.key]}
	}
}

func (loader *belongsToBatchLoader) rejectAll(requests []batchRequest, err error) {
	for _, request := range requests {
		request.ch <- batchResult{err: err}
	}
}

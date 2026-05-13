package directives

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/goravel/framework/contracts/database/orm"
)

type hasManyBatchLoader struct {
	orm        orm.Orm
	relation   Relation
	config     relationConfig
	resultType reflect.Type

	mu        sync.Mutex
	scheduled bool
	pending   []batchRequest
}

func newHasManyBatchLoader(orm orm.Orm, relation Relation, config relationConfig, resultType reflect.Type) *hasManyBatchLoader {
	return &hasManyBatchLoader{
		orm:        orm,
		relation:   relation,
		config:     config,
		resultType: resultType,
	}
}

func (loader *hasManyBatchLoader) Load(ctx context.Context, parent any) (any, error) {
	localValue := resolveFieldValue(parent, loader.relation.LocalKey)
	if localValue == nil {
		return loader.emptyResult(), nil
	}

	expected, strictExpected := expectedBatchSize(ctx)

	request := batchRequest{
		ctx:            ctx,
		key:            valueKey(localValue),
		value:          localValue,
		expected:       expected,
		strictExpected: strictExpected,
		ch:             make(chan batchResult, 1),
	}

	loader.mu.Lock()
	loader.pending = append(loader.pending, request)
	if !loader.scheduled {
		loader.scheduled = true
		wait := loader.config.batchWait
		if wait <= 0 {
			wait = defaultBatchWait
		}
		time.AfterFunc(wait, loader.dispatch)
	}
	loader.mu.Unlock()

	select {
	case result := <-request.ch:
		return result.value, result.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (loader *hasManyBatchLoader) dispatch() {
	loader.mu.Lock()
	requests := loader.pending
	loader.pending = nil
	loader.scheduled = false
	loader.mu.Unlock()

	if len(requests) == 0 {
		return
	}

	if loader.resultType == nil {
		loader.dispatchMaps(requests)
		return
	}

	values := uniqueValues(requests)
	dest := reflect.New(loader.resultType)
	query := loader.orm.Query().Table(loader.relation.Table)
	query = loader.config.applyModifiers(requests[0].ctx, query, loader.relation)
	query = query.WhereIn(loader.relation.ForeignKey, values)

	if err := query.Get(dest.Interface()); err != nil {
		loader.rejectAll(requests, err)
		return
	}

	grouped := map[string][]reflect.Value{}
	records := dest.Elem()
	for i := 0; i < records.Len(); i++ {
		record := records.Index(i)
		foreignValue := resolveFieldValue(record.Interface(), loader.relation.ForeignKey)
		if foreignValue == nil {
			continue
		}
		key := valueKey(foreignValue)
		grouped[key] = append(grouped[key], record)
	}

	for _, request := range requests {
		result := reflect.MakeSlice(loader.resultType, 0, len(grouped[request.key]))
		for _, record := range grouped[request.key] {
			result = reflect.Append(result, record)
		}
		request.ch <- batchResult{value: result.Interface()}
	}
}

func (loader *hasManyBatchLoader) dispatchMaps(requests []batchRequest) {
	values := uniqueValues(requests)
	var records []map[string]any
	query := loader.orm.Query().Table(loader.relation.Table)
	query = loader.config.applyModifiers(requests[0].ctx, query, loader.relation)
	query = query.WhereIn(loader.relation.ForeignKey, values)

	if err := query.Get(&records); err != nil {
		loader.rejectAll(requests, err)
		return
	}

	grouped := map[string][]map[string]any{}
	for _, record := range records {
		foreignValue, ok := record[loader.relation.ForeignKey]
		if !ok {
			continue
		}
		key := valueKey(foreignValue)
		grouped[key] = append(grouped[key], record)
	}

	for _, request := range requests {
		request.ch <- batchResult{value: grouped[request.key]}
	}
}

func (loader *hasManyBatchLoader) rejectAll(requests []batchRequest, err error) {
	for _, request := range requests {
		request.ch <- batchResult{err: err}
	}
}

func (loader *hasManyBatchLoader) emptyResult() any {
	if loader.resultType == nil {
		return []map[string]any{}
	}
	return reflect.MakeSlice(loader.resultType, 0, 0).Interface()
}

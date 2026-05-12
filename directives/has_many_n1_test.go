package directives

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goravel/framework/contracts/database/orm"
)

type countingQuery struct {
	orm.Query
	counter *int64
}

func (q *countingQuery) Table(name string, args ...any) orm.Query {
	return &countingTableQuery{counter: q.counter}
}

func (q *countingQuery) WhereIn(field string, values []any) orm.Query {
	return &countingTableQuery{counter: q.counter}
}

type countingTableQuery struct {
	orm.Query
	counter *int64
}

func (q *countingTableQuery) Table(name string, args ...any) orm.Query {
	return q
}

func (q *countingTableQuery) WhereIn(field string, values []any) orm.Query {
	return q
}

func (q *countingTableQuery) Get(dest any) error {
	atomic.AddInt64(q.counter, 1)
	return nil
}

type countingOrm struct {
	orm.Orm
	counter *int64
}

func (o *countingOrm) Query() orm.Query {
	return &countingQuery{counter: o.counter}
}

func (o *countingOrm) Connection(name string) orm.Orm {
	return o
}

func (o *countingOrm) WithContext(ctx context.Context) orm.Orm {
	return o
}

type TestParent struct {
	ID       uint64
	Children []*TestChild
}

type TestChild struct {
	ParentID uint64
	Name     string
}

func TestHasManyBatchLoader_NoNPlusOne(t *testing.T) {
	var queryCount int64
	mockOrm := &countingOrm{counter: &queryCount}

	registry := NewBatchRegistry()
	ctx := WithBatchRegistry(context.Background(), registry)

	relation := Relation{
		Kind:       "hasMany",
		Table:      "children",
		ForeignKey: "parent_id",
		LocalKey:   "ID",
		FieldName:  "Children",
	}

	loader := newHasManyBatchLoader(mockOrm, relation, newRelationConfig(nil), reflectSliceType[[]*TestChild]())

	testCases := []int{1, 2, 5, 10, 100}

	for _, count := range testCases {
		atomic.StoreInt64(&queryCount, 0)
		runCtx := withExpectedBatchSize(ctx, count)

		var wg sync.WaitGroup
		results := make([]any, count)
		errors := make([]error, count)

		for i := 0; i < count; i++ {
			parent := &TestParent{ID: uint64(i + 1)}
			wg.Add(1)
			go func(idx int, p *TestParent, requestCtx context.Context) {
				defer wg.Done()
				result, err := loader.Load(requestCtx, p)
				results[idx] = result
				errors[idx] = err
			}(i, parent, runCtx)
		}

		time.Sleep(50 * time.Millisecond)
		wg.Wait()

		finalQueryCount := atomic.LoadInt64(&queryCount)

		for i := 0; i < count; i++ {
			if errors[i] != nil {
				t.Errorf("Load(%d) failed: %v", i, errors[i])
			}
		}

		if finalQueryCount != 1 {
			t.Errorf("Expected 1 query for %d parents, got %d — N+1 detected!", count, finalQueryCount)
		}
	}
}

func TestHasManyBatchLoader_NoNPlusOne_ConcurrentBatching(t *testing.T) {
	var queryCount int64
	mockOrm := &countingOrm{counter: &queryCount}

	registry := NewBatchRegistry()
	ctx := WithBatchRegistry(context.Background(), registry)

	relation := Relation{
		Kind:       "hasMany",
		Table:      "children",
		ForeignKey: "parent_id",
		LocalKey:   "ID",
		FieldName:  "Children",
	}

	loader := newHasManyBatchLoader(mockOrm, relation, newRelationConfig(nil), reflectSliceType[[]*TestChild]())

	done := make(chan struct{})
	parentCount := 20
	var wg sync.WaitGroup

	atomic.StoreInt64(&queryCount, 0)
	ctx = withExpectedBatchSize(ctx, parentCount)

	for i := 0; i < parentCount; i++ {
		parent := &TestParent{ID: uint64(i + 1)}
		wg.Add(1)
		go func(p *TestParent) {
			defer wg.Done()
			<-done
			_, _ = loader.Load(ctx, p)
		}(parent)
	}

	time.Sleep(10 * time.Millisecond)
	close(done)

	wg.Wait()
	time.Sleep(100 * time.Millisecond)

	finalQueryCount := atomic.LoadInt64(&queryCount)
	if finalQueryCount != 1 {
		t.Errorf("Expected 1 query for %d concurrent parents, got %d — N+1 detected!", parentCount, finalQueryCount)
	}
}

func TestHasManyBatchLoader_CacheReuse(t *testing.T) {
	var queryCount int64
	mockOrm := &countingOrm{counter: &queryCount}

	registry := NewBatchRegistry()
	ctx := WithBatchRegistry(context.Background(), registry)

	relation := Relation{
		Kind:       "hasMany",
		Table:      "children",
		ForeignKey: "parent_id",
		LocalKey:   "ID",
		FieldName:  "Children",
	}

	loader1 := batchLoaderInstance(ctx, relationBatchKey(ctx, relation), func() *hasManyBatchLoader {
		return newHasManyBatchLoader(mockOrm, relation, newRelationConfig(nil), reflectSliceType[[]*TestChild]())
	})

	loader2 := batchLoaderInstance(ctx, relationBatchKey(ctx, relation), func() *hasManyBatchLoader {
		return newHasManyBatchLoader(mockOrm, relation, newRelationConfig(nil), reflectSliceType[[]*TestChild]())
	})

	if loader1 != loader2 {
		t.Error("Batch loader cache reuse failed — second call returned different loader")
	}
}

func reflectSliceType[T any]() reflect.Type {
	var zero T
	return reflect.TypeOf(zero)
}

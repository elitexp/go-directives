package directives

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/goravel/framework/contracts/database/orm"
	"github.com/vektah/gqlparser/v2/ast"
)

const defaultBatchWait = 0

type Relation struct {
	Kind       string
	Table      string
	ForeignKey string
	LocalKey   string
	OwnerKey   string
	FieldName  string
	FieldArgs  map[string]any
}

type QueryModifier func(ctx context.Context, query orm.Query, relation Relation) orm.Query

type relationConfig struct {
	batchWait time.Duration
	modifiers []QueryModifier
}

type RelationOption func(*relationConfig)

func WithBatchWait(wait time.Duration) RelationOption {
	return func(config *relationConfig) {
		config.batchWait = wait
	}
}

func WithQueryModifier(modifier QueryModifier) RelationOption {
	return func(config *relationConfig) {
		config.modifiers = append(config.modifiers, modifier)
	}
}

func newRelationConfig(options []RelationOption) relationConfig {
	config := relationConfig{batchWait: defaultBatchWait}
	for _, option := range options {
		option(&config)
	}
	return config
}

func (config relationConfig) applyModifiers(ctx context.Context, query orm.Query, relation Relation) orm.Query {
	for _, modifier := range config.modifiers {
		if modifier != nil {
			query = modifier(ctx, query, relation)
		}
	}
	return query
}

func (d *BaseDirective) FieldArgs() map[string]any {
	if d.fieldContext == nil || d.fieldContext.Args == nil {
		return map[string]any{}
	}
	return d.fieldContext.Args
}

func relationBatchKey(ctx context.Context, relation Relation) string {
	parts := []string{
		relation.Kind,
		relation.Table,
		relation.ForeignKey,
		relation.LocalKey,
		relation.OwnerKey,
		fieldPathWithoutLists(ctx),
		formatArgs(relation.FieldArgs),
	}
	return strings.Join(parts, "|")
}

func fieldPathWithoutLists(ctx context.Context) string {
	field := graphql.GetFieldContext(ctx)
	if field == nil {
		return ""
	}

	path := field.Path()
	parts := make([]string, 0, len(path))
	for _, element := range path {
		if name, ok := element.(ast.PathName); ok {
			parts = append(parts, string(name))
		}
	}
	return strings.Join(parts, ".")
}

func formatArgs(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}

	keys := make([]string, 0, len(args))
	for key := range args {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", key, args[key]))
	}
	return strings.Join(parts, ";")
}

func valueKey(value any) string {
	return fmt.Sprintf("%T:%v", value, value)
}

func uniqueValues(requests []batchRequest) []any {
	seen := map[string]bool{}
	values := make([]any, 0, len(requests))
	for _, request := range requests {
		key := valueKey(request.value)
		if seen[key] {
			continue
		}
		seen[key] = true
		values = append(values, request.value)
	}
	return values
}

type batchRequest struct {
	ctx            context.Context
	key            string
	value          any
	expected       int
	strictExpected bool
	ch             chan batchResult
}

type batchResult struct {
	value any
	err   error
}

type expectedBatchSizeContextKey struct{}

type batchSizeHint struct {
	size int
}

func withExpectedBatchSize(ctx context.Context, size int) context.Context {
	if size <= 0 {
		return ctx
	}

	return context.WithValue(ctx, expectedBatchSizeContextKey{}, batchSizeHint{size: size})
}

func expectedBatchSize(ctx context.Context) (int, bool) {
	if ctx == nil {
		return 0, false
	}

	if hint, ok := ctx.Value(expectedBatchSizeContextKey{}).(batchSizeHint); ok && hint.size > 0 {
		return hint.size, true
	}

	field := graphql.GetFieldContext(ctx)
	if field == nil {
		return 0, false
	}

	for parent := field.Parent; parent != nil; parent = parent.Parent {
		if parent.Index == nil || parent.Parent == nil {
			continue
		}

		if size := sizedResultLen(parent.Parent.Result); size > 0 {
			return size, false
		}

		break
	}

	return 1, false
}

func sizedResultLen(result any) int {
	if result == nil {
		return 0
	}

	value := reflect.ValueOf(result)
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return 0
		}
		value = value.Elem()
	}

	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		return 0
	}

	return value.Len()
}

func maxExpectedBatchSize(requests []batchRequest) (int, bool) {
	maxExpected := 0
	strictExpected := false
	for _, request := range requests {
		if request.expected > maxExpected {
			maxExpected = request.expected
		}
		if request.strictExpected {
			strictExpected = true
		}
	}

	return maxExpected, strictExpected
}

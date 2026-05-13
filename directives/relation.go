package directives

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/goravel/framework/contracts/database/orm"
	"github.com/vektah/gqlparser/v2/ast"
)

const defaultBatchWait = time.Millisecond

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
		parts = append(parts, fmt.Sprintf("%s=%s", key, formatArgValue(args[key])))
	}
	return strings.Join(parts, ";")
}

func formatArgValue(value any) string {
	normalized := normalizeArgValue(reflect.ValueOf(value))

	encoded, err := json.Marshal(normalized)
	if err == nil {
		return string(encoded)
	}

	return fmt.Sprintf("%v", normalized)
}

func normalizeArgValue(value reflect.Value) any {
	if !value.IsValid() {
		return nil
	}

	for value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}

	switch value.Kind() {
	case reflect.Bool:
		return value.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return value.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return value.Uint()
	case reflect.Float32, reflect.Float64:
		return value.Float()
	case reflect.String:
		return value.String()
	case reflect.Slice, reflect.Array:
		items := make([]any, value.Len())
		for i := 0; i < value.Len(); i++ {
			items[i] = normalizeArgValue(value.Index(i))
		}
		return items
	case reflect.Map:
		if value.Type().Key().Kind() == reflect.String {
			mapped := make(map[string]any, value.Len())
			for _, key := range value.MapKeys() {
				mapped[key.String()] = normalizeArgValue(value.MapIndex(key))
			}
			return mapped
		}

		type pair struct {
			Key   string `json:"key"`
			Value any    `json:"value"`
		}

		pairs := make([]pair, 0, value.Len())
		for _, key := range value.MapKeys() {
			pairs = append(pairs, pair{
				Key:   fmt.Sprintf("%v", normalizeArgValue(key)),
				Value: normalizeArgValue(value.MapIndex(key)),
			})
		}

		sort.Slice(pairs, func(i, j int) bool {
			return pairs[i].Key < pairs[j].Key
		})

		return pairs
	default:
		if value.CanInterface() {
			return value.Interface()
		}
	}

	return fmt.Sprintf("%v", value)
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

	// Walk up through ALL ancestor list levels and compute the product of
	// their sizes. This gives the total expected number of items at this
	// nesting depth across all parent branches.
	//
	// For example, with query: users { officeUserRoles { role { name } } }
	//   - role's parent officeUserRoles[i] has a list size of K (per user)
	//   - officeUserRoles' parent users[j] has a list size of N (total users)
	//   - product = K * N = total role lookups expected
	//
	// Without this, a belongsTo nested under a hasMany only sees the
	// immediate parent's list size (e.g. 1), causing premature dispatch
	// and N+1 queries.
	product := 0
	for parent := field.Parent; parent != nil; parent = parent.Parent {
		if parent.Index == nil || parent.Parent == nil {
			continue
		}

		if size := sizedResultLen(parent.Parent.Result); size > 0 {
			if product == 0 {
				product = size
			} else {
				product *= size
			}
		}
	}

	if product > 0 {
		return product, false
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

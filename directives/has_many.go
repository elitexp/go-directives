package directives

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/goravel/framework/contracts/database/orm"
)

type HasManyDirective struct {
	BaseDirective
	orm    orm.Orm
	config relationConfig
}

func NewHasManyDirective(orm orm.Orm, options ...RelationOption) *HasManyDirective {
	return &HasManyDirective{orm: orm, config: newRelationConfig(options)}
}

func (d *HasManyDirective) Resolve(ctx context.Context, obj any, next graphql.Resolver, args map[string]any) (any, error) {
	if obj == nil {
		return next(ctx)
	}

	table, _ := d.ArgValue("table", "").(string)
	foreignKey, _ := d.ArgValue("foreignKey", "").(string)
	localKey, _ := d.ArgValue("localKey", "").(string)
	if table == "" || foreignKey == "" || localKey == "" {
		return nil, fmt.Errorf("@hasMany requires table, foreignKey, and localKey arguments")
	}

	fieldName := fieldNameFromContext(ctx)
	if fieldName != "" {
		if preloaded, ok := findFieldValue(obj, fieldName); ok {
			if preloaded.Kind() == reflect.Slice && !preloaded.IsNil() {
				return preloaded.Interface(), nil
			}
			if preloaded.Kind() == reflect.Pointer && !preloaded.IsNil() {
				return preloaded.Interface(), nil
			}
			if preloaded.Kind() != reflect.Slice && preloaded.Kind() != reflect.Pointer {
				return preloaded.Interface(), nil
			}
		}
	}

	relation := Relation{
		Kind:       "hasMany",
		Table:      table,
		ForeignKey: foreignKey,
		LocalKey:   localKey,
		FieldName:  fieldName,
		FieldArgs:  d.FieldArgs(),
	}

	loader := batchLoaderInstance(ctx, relationBatchKey(ctx, relation), func() *hasManyBatchLoader {
		return newHasManyBatchLoader(d.orm, relation, d.config, sliceTypeForField(obj, fieldName))
	})

	result, err := loader.Load(ctx, obj)
	if err != nil {
		return nil, fmt.Errorf("failed to load %s for %s: %w", table, localKey, err)
	}
	return result, nil
}

func resolveFieldValue(obj any, field string) any {
	if fieldValue, ok := findFieldValue(obj, field); ok {
		return fieldValue.Interface()
	}
	return nil
}

func findFieldValue(obj any, field string) (reflect.Value, bool) {
	if obj == nil || field == "" {
		return reflect.Value{}, false
	}

	value := reflect.ValueOf(obj)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return reflect.Value{}, false
		}
		value = value.Elem()
	}

	if value.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}

	for i := 0; i < value.NumField(); i++ {
		fieldType := value.Type().Field(i)
		if !fieldType.IsExported() {
			continue
		}
		if !matchesField(fieldType, field) {
			continue
		}
		return value.Field(i), true
	}

	return reflect.Value{}, false
}

func newSliceForField(obj any, field string) (reflect.Value, bool) {
	fieldValue, ok := findFieldValue(obj, field)
	if !ok || fieldValue.Kind() != reflect.Slice {
		return reflect.Value{}, false
	}

	return reflect.New(fieldValue.Type()), true
}

func sliceTypeForField(obj any, field string) reflect.Type {
	fieldValue, ok := findFieldValue(obj, field)
	if !ok || fieldValue.Kind() != reflect.Slice {
		return nil
	}

	return fieldValue.Type()
}

func emptySliceForField(obj any, field string) any {
	fieldValue, ok := findFieldValue(obj, field)
	if !ok || fieldValue.Kind() != reflect.Slice {
		return nil
	}

	return reflect.MakeSlice(fieldValue.Type(), 0, 0).Interface()
}

func fieldNameFromContext(ctx context.Context) string {
	field := graphql.GetFieldContext(ctx)
	if field == nil || field.Field.Field == nil {
		return ""
	}
	return field.Field.Name
}

func matchesField(field reflect.StructField, name string) bool {
	if field.Name == name {
		return true
	}

	jsonTag := field.Tag.Get("json")
	jsonTag = strings.Split(jsonTag, ",")[0]
	if jsonTag != "" && jsonTag != "-" && jsonTag == name {
		return true
	}

	gormTag := field.Tag.Get("gorm")
	if gormTag == "" {
		return false
	}

	for _, part := range strings.Split(gormTag, ";") {
		key, value, ok := strings.Cut(part, ":")
		if ok && key == "column" && value == name {
			return true
		}
	}

	return false
}

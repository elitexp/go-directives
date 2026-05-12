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
	orm orm.Orm
}

func NewHasManyDirective(orm orm.Orm) *HasManyDirective {
	return &HasManyDirective{orm: orm}
}

func (d *HasManyDirective) Resolve(ctx context.Context, obj any, next graphql.Resolver, args map[string]any) (any, error) {
	if obj == nil {
		return next(ctx)
	}

	if resolved, err := next(ctx); err != nil {
		return nil, err
	} else if hasResolvedValue(resolved) {
		return resolved, nil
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

	value := resolveFieldValue(obj, localKey)
	if value == nil {
		if empty := emptySliceForField(obj, fieldName); empty != nil {
			return empty, nil
		}
		return []map[string]any{}, nil
	}

	if dest, ok := newSliceForField(obj, fieldName); ok {
		if err := d.orm.Query().Table(table).Where(foreignKey, value).Get(dest.Interface()); err != nil {
			return nil, fmt.Errorf("failed to load %s for %s: %w", table, localKey, err)
		}
		return dest.Elem().Interface(), nil
	}

	var records []map[string]any
	if err := d.orm.Query().Table(table).Where(foreignKey, value).Get(&records); err != nil {
		return nil, fmt.Errorf("failed to load %s for %s: %w", table, localKey, err)
	}

	return records, nil
}

func hasResolvedValue(value any) bool {
	if value == nil {
		return false
	}

	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !reflected.IsNil()
	default:
		return true
	}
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

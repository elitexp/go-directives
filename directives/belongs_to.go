package directives

import (
	"context"
	"fmt"
	"reflect"

	"github.com/99designs/gqlgen/graphql"
	"github.com/goravel/framework/contracts/database/orm"
)

type BelongsToDirective struct {
	BaseDirective
	orm    orm.Orm
	config relationConfig
}

func NewBelongsToDirective(orm orm.Orm, options ...RelationOption) *BelongsToDirective {
	return &BelongsToDirective{orm: orm, config: newRelationConfig(options)}
}

func (d *BelongsToDirective) Resolve(ctx context.Context, obj any, next graphql.Resolver, args map[string]any) (any, error) {
	if obj == nil {
		return next(ctx)
	}

	table, _ := d.ArgValue("table", "").(string)
	foreignKey, _ := d.ArgValue("foreignKey", "").(string)
	ownerKey, _ := d.ArgValue("ownerKey", "").(string)
	if table == "" || foreignKey == "" || ownerKey == "" {
		return nil, fmt.Errorf("@belongsTo requires table, foreignKey, and ownerKey arguments")
	}

	fieldName := fieldNameFromContext(ctx)
	if fieldName != "" {
		if preloaded, ok := findFieldValue(obj, fieldName); ok {
			if preloaded.Kind() == reflect.Pointer && !preloaded.IsNil() {
				return preloaded.Interface(), nil
			}
			if preloaded.Kind() != reflect.Pointer && preloaded.IsValid() && preloaded.CanInterface() && !preloaded.IsZero() {
				return preloaded.Interface(), nil
			}
		}
	}

	relation := Relation{
		Kind:       "belongsTo",
		Table:      table,
		ForeignKey: foreignKey,
		OwnerKey:   ownerKey,
		FieldName:  fieldName,
		FieldArgs:  d.FieldArgs(),
	}

	loader := batchLoaderInstance(ctx, relationBatchKey(ctx, relation), func() *belongsToBatchLoader {
		return newBelongsToBatchLoader(d.orm, relation, d.config, resultTypeForField(obj, fieldName))
	})

	result, err := loader.Load(ctx, obj)
	if err != nil {
		return nil, fmt.Errorf("failed to load %s for %s: %w", table, foreignKey, err)
	}
	return result, nil
}

func resultTypeForField(obj any, field string) reflect.Type {
	fieldValue, ok := findFieldValue(obj, field)
	if !ok {
		return nil
	}

	if fieldValue.Kind() == reflect.Pointer || fieldValue.Kind() == reflect.Struct {
		return fieldValue.Type()
	}

	return nil
}

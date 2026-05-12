package directives

import (
	"context"
	"fmt"

	"github.com/99designs/gqlgen/graphql"
)

type Registry struct {
	factories map[string]func() DirectiveResolver
}

type DirectiveResolver interface {
	Directive
	Resolve(ctx context.Context, obj any, next graphql.Resolver, args map[string]any) (any, error)
}

func NewRegistry() *Registry {
	return &Registry{factories: map[string]func() DirectiveResolver{}}
}

func (r *Registry) Register(name string, factory func() DirectiveResolver) {
	if r.factories == nil {
		r.factories = map[string]func() DirectiveResolver{}
	}
	r.factories[name] = factory
}

func (r *Registry) Resolver(name string) func(ctx context.Context, obj any, next graphql.Resolver, args map[string]any) (any, error) {
	return func(ctx context.Context, obj any, next graphql.Resolver, args map[string]any) (any, error) {
		factory, ok := r.factories[name]
		if !ok {
			return nil, fmt.Errorf("directive '%s' is not registered", name)
		}
		directive := factory()
		if directive == nil {
			return nil, fmt.Errorf("directive '%s' factory returned nil", name)
		}
		if fc := graphql.GetFieldContext(ctx); fc != nil {
			directive.SetFieldContext(fc)
		}
		if setter, ok := directive.(interface {
			SetDirectiveArgs(map[string]any)
		}); ok {
			setter.SetDirectiveArgs(args)
		}
		if setter, ok := directive.(interface {
			SetDirectiveName(string)
		}); ok {
			setter.SetDirectiveName(name)
		}
		return directive.Resolve(ctx, obj, next, args)
	}
}

func (r *Registry) ResolverHasMany(name string) func(ctx context.Context, obj any, next graphql.Resolver, table string, foreignKey string, localKey string) (any, error) {
	resolver := r.Resolver(name)
	return func(ctx context.Context, obj any, next graphql.Resolver, table string, foreignKey string, localKey string) (any, error) {
		args := map[string]any{
			"table":      table,
			"foreignKey": foreignKey,
			"localKey":   localKey,
		}
		return resolver(ctx, obj, next, args)
	}
}

func (r *Registry) ResolverBelongsTo(name string) func(ctx context.Context, obj any, next graphql.Resolver, table string, foreignKey string, ownerKey string) (any, error) {
	resolver := r.Resolver(name)
	return func(ctx context.Context, obj any, next graphql.Resolver, table string, foreignKey string, ownerKey string) (any, error) {
		args := map[string]any{
			"table":      table,
			"foreignKey": foreignKey,
			"ownerKey":   ownerKey,
		}
		return resolver(ctx, obj, next, args)
	}
}

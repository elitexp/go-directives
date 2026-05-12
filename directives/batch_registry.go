package directives

import (
	"context"
	"sync"
)

type batchRegistryContextKey struct{}

type BatchRegistry struct {
	mu      sync.Mutex
	loaders map[string]any
}

func NewBatchRegistry() *BatchRegistry {
	return &BatchRegistry{loaders: map[string]any{}}
}

func WithBatchRegistry(ctx context.Context, registry *BatchRegistry) context.Context {
	if registry == nil {
		registry = NewBatchRegistry()
	}
	return context.WithValue(ctx, batchRegistryContextKey{}, registry)
}

func BatchRegistryFromContext(ctx context.Context) *BatchRegistry {
	registry, _ := ctx.Value(batchRegistryContextKey{}).(*BatchRegistry)
	return registry
}

func (registry *BatchRegistry) Instance(key string, makeInstance func() any) any {
	registry.mu.Lock()
	defer registry.mu.Unlock()

	if registry.loaders == nil {
		registry.loaders = map[string]any{}
	}

	if loader, ok := registry.loaders[key]; ok {
		return loader
	}

	loader := makeInstance()
	registry.loaders[key] = loader
	return loader
}

func batchLoaderInstance[T any](ctx context.Context, key string, makeInstance func() T) T {
	registry := BatchRegistryFromContext(ctx)
	if registry == nil {
		return makeInstance()
	}

	return registry.Instance(key, func() any {
		return makeInstance()
	}).(T)
}

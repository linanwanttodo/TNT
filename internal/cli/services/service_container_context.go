// 在调用链上携带 ServiceContainer 的上下文辅助：默认使用进程级容器，
// 视图或测试可注入显式容器（对应 TS 的 React ServiceContainerContext / Provider）。
//
// 来源：extensions/cli/src/services/ServiceContainerContext.tsx
package services

import (
	"context"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type serviceContainerContextKey struct{}

// WithServiceContainer 返回携带指定容器的 context；
// container 为空时保持原样，读取时回退到默认容器。
func WithServiceContainer(ctx context.Context, container *coreservices.ServiceContainer) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if container == nil {
		return ctx
	}
	return context.WithValue(ctx, serviceContainerContextKey{}, container)
}

// ServiceContainerFromContext 读取当前上下文中的容器；
// 未显式提供时回退到进程级 serviceContainer（TS 的 createContext 默认值）。
func ServiceContainerFromContext(ctx context.Context) *coreservices.ServiceContainer {
	if ctx != nil {
		if container, ok := ctx.Value(serviceContainerContextKey{}).(*coreservices.ServiceContainer); ok && container != nil {
			return container
		}
	}
	return coreservices.ServiceContainerInstance
}

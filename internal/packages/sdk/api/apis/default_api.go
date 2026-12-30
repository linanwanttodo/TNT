// 文件说明：TNT IDE API 的生成客户端 DefaultApi（assistant 列表/详情、模型加购
// 结算链接、组织策略、密钥同步），是 TS DefaultApi.ts 的 Go 等价实现。
// 来源：packages/sdk/typescript/api/src/apis/DefaultApi.ts
package apis

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/sdk/api"
	"github.com/linanwanttodo/TNT/internal/packages/sdk/api/models"
)

// GetAssistantRequest 是 GetAssistant 的请求参数。
type GetAssistantRequest struct {
	OwnerSlug      string
	PackageSlug    string
	AlwaysUseProxy GetAssistantAlwaysUseProxyEnum
	OrganizationID string
}

// GetModelsAddOnCheckoutUrlRequest 是 GetModelsAddOnCheckoutUrl 的请求参数。
type GetModelsAddOnCheckoutUrlRequest struct {
	ProfileID       string
	VscodeURIScheme string
}

// ListAssistantsRequest 是 ListAssistants 的请求参数。
type ListAssistantsRequest struct {
	AlwaysUseProxy ListAssistantsAlwaysUseProxyEnum
	OrganizationID string
}

// SyncSecretsOperationRequest 是 SyncSecrets 的请求参数。
type SyncSecretsOperationRequest struct {
	SyncSecretsRequest *models.SyncSecretsRequest
}

// GetAssistantAlwaysUseProxyEnum 是 alwaysUseProxy 查询参数的枚举值。
type GetAssistantAlwaysUseProxyEnum string

const (
	GetAssistantAlwaysUseProxyEnumTrue  GetAssistantAlwaysUseProxyEnum = "true"
	GetAssistantAlwaysUseProxyEnumFalse GetAssistantAlwaysUseProxyEnum = "false"
)

// ListAssistantsAlwaysUseProxyEnum 是 alwaysUseProxy 查询参数的枚举值。
type ListAssistantsAlwaysUseProxyEnum string

const (
	ListAssistantsAlwaysUseProxyEnumTrue  ListAssistantsAlwaysUseProxyEnum = "true"
	ListAssistantsAlwaysUseProxyEnumFalse ListAssistantsAlwaysUseProxyEnum = "false"
)

// DefaultApi 是生成 API 的默认实现。
type DefaultApi struct {
	*api.BaseAPI
}

// NewDefaultApi 创建 DefaultApi；配置为 nil 时使用 api.DefaultConfig。
func NewDefaultApi(configuration *api.Configuration) *DefaultApi {
	return &DefaultApi{BaseAPI: api.NewBaseAPI(configuration)}
}

// WithMiddleware 返回追加中间件后的新实例（保持 DefaultApi 类型）。
func (a *DefaultApi) WithMiddleware(middlewares ...api.Middleware) *DefaultApi {
	return &DefaultApi{BaseAPI: a.BaseAPI.WithMiddleware(middlewares...)}
}

// WithPreMiddleware 返回追加 pre 钩子后的新实例。
func (a *DefaultApi) WithPreMiddleware(preMiddlewares ...api.PreMiddleware) *DefaultApi {
	return &DefaultApi{BaseAPI: a.BaseAPI.WithPreMiddleware(preMiddlewares...)}
}

// WithPostMiddleware 返回追加 post 钩子后的新实例。
func (a *DefaultApi) WithPostMiddleware(postMiddlewares ...api.PostMiddleware) *DefaultApi {
	return &DefaultApi{BaseAPI: a.BaseAPI.WithPostMiddleware(postMiddlewares...)}
}

// authorizationHeader 在配置了 accessToken 时附加 Bearer 认证头。
func (a *DefaultApi) authorizationHeader(headers api.HTTPHeaders) error {
	token := a.Configuration().AccessToken()
	if token == nil {
		return nil
	}
	tokenString, err := token("apiKeyAuth", nil)
	if err != nil {
		return err
	}
	if tokenString != "" {
		headers["Authorization"] = "Bearer " + tokenString
	}
	return nil
}

// GetAssistantRaw 按 owner/package slug 拉取单个 assistant 配置（原始响应）。
func (a *DefaultApi) GetAssistantRaw(ctx context.Context, request GetAssistantRequest, initOverrides ...api.InitOverrideFunc) (*api.JSONApiResponse[models.GetAssistant200Response], error) {
	if request.OwnerSlug == "" {
		return nil, &api.RequiredError{Field: "ownerSlug", Msg: "Required parameter \"ownerSlug\" was null or undefined when calling getAssistant()."}
	}
	if request.PackageSlug == "" {
		return nil, &api.RequiredError{Field: "packageSlug", Msg: "Required parameter \"packageSlug\" was null or undefined when calling getAssistant()."}
	}

	query := api.HTTPQuery{}
	if request.AlwaysUseProxy != "" {
		query["alwaysUseProxy"] = string(request.AlwaysUseProxy)
	}
	if request.OrganizationID != "" {
		query["organizationId"] = request.OrganizationID
	}

	headers := api.HTTPHeaders{}
	if err := a.authorizationHeader(headers); err != nil {
		return nil, err
	}

	path := "/ide/get-assistant/{ownerSlug}/{packageSlug}"
	path = strings.Replace(path, "{ownerSlug}", api.EncodeURIComponent(request.OwnerSlug), 1)
	path = strings.Replace(path, "{packageSlug}", api.EncodeURIComponent(request.PackageSlug), 1)

	response, err := a.Request(ctx, api.RequestOpts{
		Path:    path,
		Method:  "GET",
		Headers: headers,
		Query:   query,
	}, initOverrides...)
	if err != nil {
		return nil, err
	}
	return api.NewJSONApiResponse(response, func(jsonValue any) models.GetAssistant200Response {
		return models.GetAssistant200ResponseFromJSON(jsonValue)
	}), nil
}

// GetAssistant 按 owner/package slug 拉取单个 assistant 配置。
func (a *DefaultApi) GetAssistant(ctx context.Context, request GetAssistantRequest, initOverrides ...api.InitOverrideFunc) (models.GetAssistant200Response, error) {
	response, err := a.GetAssistantRaw(ctx, request, initOverrides...)
	if err != nil {
		return models.GetAssistant200Response{}, err
	}
	return response.Value()
}

// GetModelsAddOnCheckoutUrlRaw 创建 models add-on 的 Stripe 结算会话（原始响应）。
func (a *DefaultApi) GetModelsAddOnCheckoutUrlRaw(ctx context.Context, request GetModelsAddOnCheckoutUrlRequest, initOverrides ...api.InitOverrideFunc) (*api.JSONApiResponse[models.GetModelsAddOnCheckoutUrl200Response], error) {
	query := api.HTTPQuery{}
	if request.ProfileID != "" {
		query["profile_id"] = request.ProfileID
	}
	if request.VscodeURIScheme != "" {
		query["vscode_uri_scheme"] = request.VscodeURIScheme
	}

	headers := api.HTTPHeaders{}
	if err := a.authorizationHeader(headers); err != nil {
		return nil, err
	}

	response, err := a.Request(ctx, api.RequestOpts{
		Path:    "/ide/get-models-add-on-checkout-url",
		Method:  "GET",
		Headers: headers,
		Query:   query,
	}, initOverrides...)
	if err != nil {
		return nil, err
	}
	return api.NewJSONApiResponse(response, func(jsonValue any) models.GetModelsAddOnCheckoutUrl200Response {
		return models.GetModelsAddOnCheckoutUrl200ResponseFromJSON(jsonValue)
	}), nil
}

// GetModelsAddOnCheckoutUrl 创建 models add-on 的 Stripe 结算会话并返回 URL。
func (a *DefaultApi) GetModelsAddOnCheckoutUrl(ctx context.Context, request GetModelsAddOnCheckoutUrlRequest, initOverrides ...api.InitOverrideFunc) (models.GetModelsAddOnCheckoutUrl200Response, error) {
	response, err := a.GetModelsAddOnCheckoutUrlRaw(ctx, request, initOverrides...)
	if err != nil {
		return models.GetModelsAddOnCheckoutUrl200Response{}, err
	}
	return response.Value()
}

// GetPolicyRaw 读取用户所属第一个配置了策略的组织的策略配置（原始响应）。
func (a *DefaultApi) GetPolicyRaw(ctx context.Context, initOverrides ...api.InitOverrideFunc) (*api.JSONApiResponse[models.GetPolicy200Response], error) {
	headers := api.HTTPHeaders{}
	if err := a.authorizationHeader(headers); err != nil {
		return nil, err
	}
	response, err := a.Request(ctx, api.RequestOpts{
		Path:    "/ide/policy",
		Method:  "GET",
		Headers: headers,
		Query:   api.HTTPQuery{},
	}, initOverrides...)
	if err != nil {
		return nil, err
	}
	return api.NewJSONApiResponse(response, func(jsonValue any) models.GetPolicy200Response {
		return models.GetPolicy200ResponseFromJSON(jsonValue)
	}), nil
}

// GetPolicy 读取组织策略配置。
func (a *DefaultApi) GetPolicy(ctx context.Context, initOverrides ...api.InitOverrideFunc) (models.GetPolicy200Response, error) {
	response, err := a.GetPolicyRaw(ctx, initOverrides...)
	if err != nil {
		return models.GetPolicy200Response{}, err
	}
	return response.Value()
}

// ListAssistantFullSlugsRaw 调用已临时下线的 assistant full slugs 接口（返回 429，原始响应）。
func (a *DefaultApi) ListAssistantFullSlugsRaw(ctx context.Context, initOverrides ...api.InitOverrideFunc) (*api.VoidApiResponse, error) {
	headers := api.HTTPHeaders{}
	if err := a.authorizationHeader(headers); err != nil {
		return nil, err
	}
	response, err := a.Request(ctx, api.RequestOpts{
		Path:    "/ide/list-assistant-full-slugs",
		Method:  "GET",
		Headers: headers,
		Query:   api.HTTPQuery{},
	}, initOverrides...)
	if err != nil {
		return nil, err
	}
	return &api.VoidApiResponse{Raw: response}, nil
}

// ListAssistantFullSlugs 调用已临时下线的 assistant full slugs 接口。
func (a *DefaultApi) ListAssistantFullSlugs(ctx context.Context, initOverrides ...api.InitOverrideFunc) error {
	response, err := a.ListAssistantFullSlugsRaw(ctx, initOverrides...)
	if err != nil {
		return err
	}
	return response.Value()
}

// ListAssistantsRaw 拉取完整 assistant 列表（含展开配置，原始响应）。
func (a *DefaultApi) ListAssistantsRaw(ctx context.Context, request ListAssistantsRequest, initOverrides ...api.InitOverrideFunc) (*api.JSONApiResponse[[]models.ListAssistants200ResponseInner], error) {
	query := api.HTTPQuery{}
	if request.AlwaysUseProxy != "" {
		query["alwaysUseProxy"] = string(request.AlwaysUseProxy)
	}
	if request.OrganizationID != "" {
		query["organizationId"] = request.OrganizationID
	}

	headers := api.HTTPHeaders{}
	if err := a.authorizationHeader(headers); err != nil {
		return nil, err
	}

	response, err := a.Request(ctx, api.RequestOpts{
		Path:    "/ide/list-assistants",
		Method:  "GET",
		Headers: headers,
		Query:   query,
	}, initOverrides...)
	if err != nil {
		return nil, err
	}
	return api.NewJSONApiResponse(response, func(jsonValue any) []models.ListAssistants200ResponseInner {
		items, _ := jsonValue.([]any)
		out := make([]models.ListAssistants200ResponseInner, 0, len(items))
		for _, item := range items {
			out = append(out, models.ListAssistants200ResponseInnerFromJSON(item))
		}
		return out
	}), nil
}

// ListAssistants 拉取完整 assistant 列表。
func (a *DefaultApi) ListAssistants(ctx context.Context, request ListAssistantsRequest, initOverrides ...api.InitOverrideFunc) ([]models.ListAssistants200ResponseInner, error) {
	response, err := a.ListAssistantsRaw(ctx, request, initOverrides...)
	if err != nil {
		return nil, err
	}
	return response.Value()
}

// SyncSecretsRaw 解析并同步用户密钥（原始响应）。
func (a *DefaultApi) SyncSecretsRaw(ctx context.Context, request SyncSecretsOperationRequest, initOverrides ...api.InitOverrideFunc) (*api.JSONApiResponse[[]any], error) {
	if request.SyncSecretsRequest == nil {
		return nil, &api.RequiredError{Field: "syncSecretsRequest", Msg: "Required parameter \"syncSecretsRequest\" was null or undefined when calling syncSecrets()."}
	}

	headers := api.HTTPHeaders{}
	headers["Content-Type"] = "application/json"
	if err := a.authorizationHeader(headers); err != nil {
		return nil, err
	}

	response, err := a.Request(ctx, api.RequestOpts{
		Path:    "/ide/sync-secrets",
		Method:  "POST",
		Headers: headers,
		Query:   api.HTTPQuery{},
		Body:    models.SyncSecretsRequestToJSON(request.SyncSecretsRequest),
	}, initOverrides...)
	if err != nil {
		return nil, err
	}
	return api.NewJSONApiResponse[[]any](response, nil), nil
}

// SyncSecrets 解析并同步用户密钥。
func (a *DefaultApi) SyncSecrets(ctx context.Context, request SyncSecretsOperationRequest, initOverrides ...api.InitOverrideFunc) ([]any, error) {
	response, err := a.SyncSecretsRaw(ctx, request, initOverrides...)
	if err != nil {
		return nil, err
	}
	return response.Value()
}

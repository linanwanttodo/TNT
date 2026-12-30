// 渲染提示词模板：先预处理文件路径占位符，再替换数据/helper 占位符。
//
// 来源：core/util/handlebars/renderTemplatedString.ts
package handlebars

// RenderTemplatedString 渲染 handlebars 风格模板。
// inputData 提供 {{input}} 等变量；availableHelpers 提供上下文 provider 等异步内容；
// 其余 {{name}} 视为相对文件路径，经 getUriFromPath 定位后由 readFile 读取。
func RenderTemplatedString(
	template string,
	inputData map[string]string,
	availableHelpers []NamedHelper,
	readFile func(filepath string) (string, error),
	getUriFromPath func(path string) (string, bool),
) (string, error) {
	registered := RegisterHelpers(availableHelpers)
	ctxProviderNames := make([]string, 0, len(availableHelpers))
	for _, helper := range availableHelpers {
		ctxProviderNames = append(ctxProviderNames, helper.Name)
	}

	withLetterKeys, templateData, _ := PrepareTemplatedFilepaths(
		template,
		inputData,
		ctxProviderNames,
		readFile,
		getUriFromPath,
	)

	pending := map[string]string{}
	rendered := renderMustache(withLetterKeys, templateData, registered, pending)
	return ResolveHelperPromises(rendered, pending), nil
}

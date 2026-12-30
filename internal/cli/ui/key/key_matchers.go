// 按键匹配器：按命令检查按键是否命中其任一绑定。
//
// 来源：extensions/cli/src/ui/key/keyMatchers.ts
// （移植自 gemini-cli，Apache-2.0）
package key

// KeyMatcher 判断一个按键是否匹配某命令。
type KeyMatcher func(key Key) bool

// KeyMatchers 把每个 Command 映射到它的匹配函数。
type KeyMatchers map[Command]KeyMatcher

// MatchCommand 检查按键是否匹配某命令的任一绑定。
func MatchCommand(command Command, key Key, config KeyBindingConfig) bool {
	bindings, ok := config[command]
	if !ok {
		return false
	}
	for _, binding := range bindings {
		if binding.Matches(key) {
			return true
		}
	}
	return false
}

// CreateKeyMatchers 根据键绑定配置创建匹配器集合。
func CreateKeyMatchers(config KeyBindingConfig) KeyMatchers {
	matchers := make(KeyMatchers, len(allCommands))
	for _, command := range allCommands {
		cmd := command
		matchers[cmd] = func(key Key) bool {
			return MatchCommand(cmd, key, config)
		}
	}
	return matchers
}

// DefaultKeyMatchers 是使用默认配置的匹配器集合。
var DefaultKeyMatchers = CreateKeyMatchers(DefaultKeyBindingConfig)

// LoadKeyMatchers 加载用户自定义绑定并创建匹配器。
func LoadKeyMatchers() (matchers KeyMatchers, config KeyBindingConfig, errors []string, err error) {
	config, errors, err = LoadCustomKeybindings()
	if err != nil {
		return nil, nil, errors, err
	}
	return CreateKeyMatchers(config), config, errors, nil
}

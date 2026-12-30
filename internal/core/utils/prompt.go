// 基于标准输入的行式交互提问，以及带选项和默认值的提问循环。
//
// 来源：core/utils/prompt.ts
package utils

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// Question 打印提示并从 stdin 读取一行回答。
func Question(prompt string) (string, error) {
	fmt.Fprint(os.Stdout, prompt)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// QuestionWithChoices 反复提问直到得到允许的选项；
// 空回答且 defaultChoice 非 nil 时返回默认值，非法回答时打印 limitMessage。
func QuestionWithChoices(prompt string, choices []string, defaultChoice *string, limitMessage string) (string, error) {
	for {
		answer, err := Question(prompt)
		if err != nil {
			return "", err
		}
		if answer == "" && defaultChoice != nil {
			return *defaultChoice, nil
		}
		for _, choice := range choices {
			if choice == answer {
				return answer, nil
			}
		}
		if limitMessage != "" {
			fmt.Fprintln(os.Stdout, limitMessage)
		}
	}
}

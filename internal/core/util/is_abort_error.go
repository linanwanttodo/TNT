// 统一的取消/中止错误识别：覆盖流式取消字符串、Go 的 context.Canceled、
// 带 Name()/Code() 的错误类型以及普通 map/struct 上的 name/code 字段。
//
// 来源：core/util/isAbortError.ts
package util

import (
	"context"
	"errors"
	"reflect"
)

// IsAbortError 判断 error 是否表示中止/取消。
func IsAbortError(err any) bool {
	if err == nil {
		return false
	}

	// TS 流式取消路径里的字符串 "cancel"（大小写敏感）。
	if text, ok := err.(string); ok {
		return text == "cancel"
	}

	if goErr, ok := err.(error); ok {
		if errors.Is(goErr, context.Canceled) {
			return true
		}
		if named, ok := goErr.(interface{ Name() string }); ok && named.Name() == "AbortError" {
			return true
		}
		if coded, ok := goErr.(interface{ Code() string }); ok && coded.Code() == "ABORT_ERR" {
			return true
		}
		// 错误对象上的 Name/Code 字段（类比 JS Error 属性的检查）。
		if name, ok := stringProperty(err, "name", "Name"); ok && name == "AbortError" {
			return true
		}
		if code, ok := stringProperty(err, "code", "Code"); ok && code == "ABORT_ERR" {
			return true
		}
		return false
	}

	// 普通对象（serialized errors 等）：只认 name，不认 code（与 TS 一致）。
	if name, ok := stringProperty(err, "name", "Name"); ok && name == "AbortError" {
		return true
	}
	return false
}

// stringProperty 从 map 或结构体读取字符串字段，键名可给多个候选（JS 属性名/Go 字段名）。
func stringProperty(value any, keys ...string) (string, bool) {
	if value == nil {
		return "", false
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return "", false
		}
		for _, key := range keys {
			found := rv.MapIndex(reflect.ValueOf(key).Convert(rv.Type().Key()))
			if found.IsValid() {
				if text, ok := found.Interface().(string); ok {
					return text, true
				}
				return "", false
			}
		}
	case reflect.Struct:
		for _, key := range keys {
			field := rv.FieldByName(key)
			if field.IsValid() && field.Kind() == reflect.String && field.CanInterface() {
				return field.String(), true
			}
		}
	}
	return "", false
}

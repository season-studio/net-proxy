package common

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 深度比较：检查 m2 是否是 m1 的子集
func MapSubset(m1, m2 any) bool {
	m1Norm, ok1 := normalizeMap(m1)
	m2Norm, ok2 := normalizeMap(m2)
	if !ok1 || !ok2 {
		return false
	}
	for k, v2 := range m2Norm {
		v1, ok := m1Norm[k]
		if !ok {
			return false
		}
		if !valueEqual(v1, v2) {
			return false
		}
	}
	return true
}

// 把 map[string]any 或 map[any]any 转成 map[any]any
func normalizeMap(m any) (map[any]any, bool) {
	switch typed := m.(type) {
	case map[any]any:
		return typed, true
	case map[string]any:
		res := make(map[any]any, len(typed))
		for k, v := range typed {
			res[k] = v
		}
		return res, true
	default:
		return nil, false
	}
}

// 深度比较任意类型
func valueEqual(v1, v2 any) bool {
	switch v1Typed := v1.(type) {
	case map[any]any, map[string]any:
		return MapSubset(v1, v2)
	case []any:
		v2Typed, ok := v2.([]any)
		if !ok || len(v1Typed) != len(v2Typed) {
			return false
		}
		for i := range v1Typed {
			if !valueEqual(v1Typed[i], v2Typed[i]) {
				return false
			}
		}
		return true
	default:
		return v1 == v2
	}
}

func MergeMap(m1 map[string]any, m2 map[any]any) {
	for k, v := range m2 {
		strK := fmt.Sprint(k)
		if svm, isMap := v.(map[any]any); isMap {
			if ov, ok := m1[strK]; ok {
				if ovm, ok := ov.(map[string]any); ok {
					MergeMap(ovm, svm)
					continue
				}
			}
			m1[strK] = normalizeStrMap(svm)
		} else {
			m1[strK] = v
		}
	}
}

func normalizeStrMap(m map[any]any) map[string]any {
	d := map[string]any{}
	for k, v := range m {
		if vm, ok := v.(map[any]any); ok {
			d[fmt.Sprint(k)] = normalizeStrMap(vm)
		} else {
			d[fmt.Sprint(k)] = v
		}
	}
	return d
}

// 标准化路径表达形式
func NormalizePath(p string) string {
	if strings.HasPrefix(p, "~") {
		homeDir, err := os.UserHomeDir()
		if err == nil {
			p = strings.Replace(p, "~", homeDir, 1)
		}
	}
	return filepath.FromSlash(p)
}

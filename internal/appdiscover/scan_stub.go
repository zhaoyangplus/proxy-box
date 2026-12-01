//go:build !windows && !darwin && !linux

package appdiscover

import "errors"

func Scan() ([]RawProcess, error) {
	return nil, errors.New("不支持的系统")
}

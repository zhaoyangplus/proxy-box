//go:build !linux && !darwin && !windows

package tunservice

import (
	"errors"
	"os"
)

const candidateOpenFlags = os.O_RDONLY

func createCoreStage() (string, *os.File, func(), error) {
	return "", nil, nil, errors.New("no protected executable staging on this platform")
}

func openStagedCore(path string) (*os.File, error) { return os.Open(path) }

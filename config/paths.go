package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/hashicorp/errwrap"
)

// SystemTimeglassPath returns the system path where all
// timeglass related data is stored for this machine.
func SystemTimeglassPath() (string, error) {
	if custom := os.Getenv("COMMITTIME_HOME"); custom != "" {
		return custom, nil
	}
	if custom := os.Getenv("TIMEGLASS_HOME"); custom != "" {
		return custom, nil
	}

	if runtime.GOOS == "windows" {
		if path := os.Getenv("PROGRAMDATA"); path != "" {
			return filepath.Join(path, "Timeglass"), nil
		} else if path = os.Getenv("ALLUSERSPROFILE"); path != "" {
			return filepath.Join(path, "Timeglass"), nil
		}

		return "", fmt.Errorf("Expected environment variable 'PROGRAMDATA' or 'ALLUSERSPROFILE'")
	} else if runtime.GOOS == "darwin" {
		return filepath.Join("/", "Library", "Timeglass"), nil
	} else if runtime.GOOS == "linux" {
		return filepath.Join("/var/lib", "timeglass"), nil
	}

	return "", fmt.Errorf("Operating system is not yet supported")
}

// SystemTimeglassPathCreateIfNotExist returns SystemTimeglassPath and creates it if missing.
func SystemTimeglassPathCreateIfNotExist() (string, error) {
	path, err := SystemTimeglassPath()
	if err != nil {
		return "", err
	}

	err = os.MkdirAll(path, 0755)
	if err != nil {
		return "", errwrap.Wrapf(fmt.Sprintf("Failed to create Timeglass system dir '%s': {{err}}", path), err)
	}

	return path, nil
}

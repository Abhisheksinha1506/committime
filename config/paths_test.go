package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSystemTimeglassPathPrecedence(t *testing.T) {
	t.Setenv("COMMITTIME_HOME", "/tmp/committime-custom")
	t.Setenv("TIMEGLASS_HOME", "/tmp/timeglass-legacy")

	p, err := SystemTimeglassPath()
	assert.NoError(t, err)
	assert.Equal(t, "/tmp/committime-custom", p)
}

func TestSystemTimeglassPathFallback(t *testing.T) {
	t.Setenv("COMMITTIME_HOME", "")
	t.Setenv("TIMEGLASS_HOME", "/tmp/timeglass-legacy")

	p, err := SystemTimeglassPath()
	assert.NoError(t, err)
	assert.Equal(t, "/tmp/timeglass-legacy", p)
}

func TestSystemTimeglassPathCreateIfNotExist(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "nested", "committime")
	t.Setenv("COMMITTIME_HOME", target)
	t.Setenv("TIMEGLASS_HOME", "")

	p, err := SystemTimeglassPathCreateIfNotExist()
	assert.NoError(t, err)
	assert.Equal(t, target, p)

	info, err := os.Stat(target)
	assert.NoError(t, err)
	assert.True(t, info.IsDir())
}

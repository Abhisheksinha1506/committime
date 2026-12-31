package main

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStartStop(t *testing.T) {
	dir := setupTestProject(t)

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	timer.Stop()

	assert.False(t, timer.IsRunning())
	assert.True(t, timer.IsPaused())
	assert.False(t, timer.HasMonitor())
}

func TestDoubleStop(t *testing.T) {
	dir := setupTestProject(t)

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	timer.Stop()
	timer.Stop()

	assert.False(t, timer.IsRunning())
}

func TestNoStartStop(t *testing.T) {
	dir := setupTestProject(t)

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Stop()
	timer.Stop()

	assert.False(t, timer.IsRunning())
}

func TestStartTimer(t *testing.T) {
	dir := setupTestProject(t)

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	defer timer.Stop()

	assert.False(t, timer.IsPaused())
	assert.True(t, timer.IsRunning())
	assert.True(t, timer.HasMonitor())
	assert.Equal(t, "", timer.HasFailed())
	assert.Equal(t, time.Millisecond*5, timer.MBU())
}

func TestStartTimerDouble(t *testing.T) {
	dir := setupTestProject(t)

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	timer.Start()
	defer timer.Stop()

	assert.False(t, timer.IsPaused())
	assert.True(t, timer.IsRunning())
	assert.True(t, timer.HasMonitor())
	assert.Equal(t, "", timer.HasFailed())
	assert.Equal(t, time.Millisecond*5, timer.MBU())
}

func TestStartTimerFailedConfig(t *testing.T) {
	dir := setupTestProject(t)
	writeProjectFile(t, dir, "timeglass.json", fmt.Sprint(`{faulty: json`))

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	defer timer.Stop()

	assert.False(t, timer.IsPaused())
	assert.True(t, timer.IsRunning())
	assert.True(t, timer.HasMonitor())
	assert.Contains(t, timer.HasFailed(), "Failed to read configuration")
	assert.NotEqual(t, time.Millisecond*5, timer.MBU())
}

func TestStartTimerFailedMonitor(t *testing.T) {
	dir := setupTestProject(t)

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	moveProjectFile(t, dir, filepath.Join(dir, "..", "project_y"))

	timer.Start()
	defer timer.Stop()

	assert.False(t, timer.IsPaused())
	assert.True(t, timer.IsRunning())
	assert.False(t, timer.HasMonitor())
	assert.Contains(t, timer.HasFailed(), "Failed to create monitor") //dir no longer exists on start
	assert.NotEqual(t, time.Millisecond*5, timer.MBU())               //config file was move
}

func TestStartTimerFailedMonitorStop(t *testing.T) {
	dir := setupTestProject(t)

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	moveProjectFile(t, dir, filepath.Join(dir, "..", "project_y"))

	timer.Start()
	assert.True(t, timer.IsRunning())
	assert.False(t, timer.HasMonitor())

	timer.Stop()
	assert.False(t, timer.IsRunning())
	assert.False(t, timer.HasMonitor())
}

func TestStartTimerFailedMonitorRecover(t *testing.T) {
	dir := setupTestProject(t)

	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	moveProjectFile(t, dir, filepath.Join(dir, "..", "project_y"))

	timer.Start()
	assert.True(t, timer.IsRunning())
	assert.False(t, timer.HasMonitor())

	moveProjectFile(t, filepath.Join(dir, "..", "project_y"), dir)

	timer.Start()
	defer timer.Stop()

	assert.False(t, timer.IsPaused())
	assert.True(t, timer.IsRunning())
	assert.True(t, timer.HasMonitor())
	assert.Equal(t, "", timer.HasFailed())
	assert.Equal(t, time.Millisecond*5, timer.MBU())
}

func TestResetPauseUnpauseWhileStopped(t *testing.T) {
	dir := setupTestProject(t)
	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	defer timer.Stop()
	<-time.After(time.Millisecond * 10)

	timer.Stop()
	<-time.After(time.Millisecond)

	timer.Pause()
	timer.Unpause()

	assertTime(t, timer, time.Millisecond*10)
	timer.Reset()

	assert.Equal(t, time.Duration(0), timer.Time())
}

func TestResetWhileRunning(t *testing.T) {
	dir := setupTestProject(t)
	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	defer timer.Stop()
	<-time.After(time.Millisecond * 10)
	assertTime(t, timer, time.Millisecond*10)

	//reset but ticking
	timer.Reset()
	<-time.After(time.Millisecond * 2)
	assert.Equal(t, time.Millisecond*5, timer.Time())
}

func TestResetWhilePaused(t *testing.T) {
	dir := setupTestProject(t)
	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	// defer timer.Stop()
	<-time.After(time.Millisecond * 10)
	assertTime(t, timer, time.Millisecond*10)

	timer.Pause()
	timer.Reset()
	<-time.After(time.Millisecond * 2)
	assert.Equal(t, time.Duration(0), timer.Time())
}

func TestUnpause(t *testing.T) {
	dir := setupTestProject(t)
	timer, err := NewTimer(dir)
	assert.NoError(t, err)

	timer.Start()
	defer timer.Stop()
	<-time.After(time.Millisecond * 10)
	assertTime(t, timer, time.Millisecond*10)

	timer.Pause()
	<-time.After(time.Millisecond * 30)
	assertTime(t, timer, time.Millisecond*10)

	timer.Unpause()
	<-time.After(time.Millisecond * 5)
	assertTime(t, timer, time.Millisecond*15)
}

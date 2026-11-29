// Package loghelpers captures the standard logger's output in tests. It imports no package of
// this module, so githubclient's in-package tests can use it: testhelpers imports prview, which
// imports githubclient.
package loghelpers

import (
	"bytes"
	"log"
	"testing"
)

// CaptureLog sends the standard logger's output to the returned buffer, with main's flags, until
// the test ends.
func CaptureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	originalOutput, originalFlags := log.Writer(), log.Flags()
	t.Cleanup(func() {
		log.SetOutput(originalOutput)
		log.SetFlags(originalFlags)
	})
	var logOutput bytes.Buffer
	log.SetOutput(&logOutput)
	log.SetFlags(0)
	return &logOutput
}

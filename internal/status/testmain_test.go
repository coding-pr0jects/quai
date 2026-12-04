package status

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	cacheDir, err := os.MkdirTemp("", "quai-status-test-cache-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_CACHE_HOME", cacheDir)
	code := m.Run()
	os.RemoveAll(cacheDir)
	os.Exit(code)
}

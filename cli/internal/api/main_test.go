package api

import (
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/testenv"
)

func TestMain(m *testing.M) {
	// a test that wants the settings loop asks for it: one left running would
	// read a finished test's files
	SettingsPoll = time.Hour

	testenv.Main(m)
}

package daemon

import (
	"strings"
	"testing"
)

func TestAPIErrorNamesBothVersions(t *testing.T) {
	t.Parallel()

	if err := APIError(Info{Version: "0.62.0", API: APIVersion}, "0.62.0"); err != nil {
		t.Errorf("same API: %v", err)
	}

	newer := APIError(Info{Version: "0.70.0", API: APIVersion + 1}, "0.62.0")
	if newer == nil || !strings.Contains(newer.Error(), "update f10") || !strings.Contains(newer.Error(), "0.70.0") {
		t.Errorf("a daemon on a newer API: %v", newer)
	}

	older := APIError(Info{Version: "0.62.0", API: APIVersion - 1}, "0.70.0")
	if older == nil || !strings.Contains(older.Error(), "f10 daemon stop") {
		t.Errorf("a daemon on an older API: %v", older)
	}
}

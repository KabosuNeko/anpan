package system

import (
	"testing"
)

func TestIsNewerVersion(t *testing.T) {
	if !IsNewerVersion("1.0.0", "0.9.9") {
		t.Errorf("expected 1.0.0 > 0.9.9")
	}
	if IsNewerVersion("0.9.9", "1.0.0") {
		t.Errorf("expected 0.9.9 not > 1.0.0")
	}

	if !IsNewerVersion("0.2.0", "0.1.0") {
		t.Errorf("expected 0.2.0 > 0.1.0")
	}
	if IsNewerVersion("0.1.0", "0.2.0") {
		t.Errorf("expected 0.1.0 not > 0.2.0")
	}

	if !IsNewerVersion("0.1.1", "0.1.0") {
		t.Errorf("expected 0.1.1 > 0.1.0")
	}
	if IsNewerVersion("0.1.0", "0.1.1") {
		t.Errorf("expected 0.1.0 not > 0.1.1")
	}

	if IsNewerVersion("0.1.0", "0.1.0") {
		t.Errorf("expected equal versions to return false")
	}
	if IsNewerVersion("1.2.3", "1.2.3") {
		t.Errorf("expected equal versions to return false")
	}

	if !IsNewerVersion("v0.2.0", "0.1.0") {
		t.Errorf("expected v0.2.0 > 0.1.0")
	}
	if !IsNewerVersion("0.2.0", "v0.1.0") {
		t.Errorf("expected 0.2.0 > v0.1.0")
	}
	if IsNewerVersion("v0.1.0", "v0.1.0") {
		t.Errorf("expected equal versions to return false")
	}

	if !IsNewerVersion("0.10.0", "0.9.0") {
		t.Errorf("expected 0.10.0 > 0.9.0")
	}
	if !IsNewerVersion("0.1.10", "0.1.9") {
		t.Errorf("expected 0.1.10 > 0.1.9")
	}

	// git describe: three commits after v1.1.1
	if IsNewerVersion("1.1.1", "v1.1.1-3-gd94385f") {
		t.Errorf("expected 1.1.1 not > v1.1.1-3-gd94385f")
	}
	if !IsNewerVersion("1.1.2", "v1.1.1-3-gd94385f") {
		t.Errorf("expected 1.1.2 > v1.1.1-3-gd94385f")
	}

	// Without a version number every release counts as newer.
	for _, current := range []string{"dev", "d94385f", "d94385f-dirty"} {
		if !IsNewerVersion("1.1.1", current) {
			t.Errorf("expected 1.1.1 > %s", current)
		}
	}
}

func TestParseSemver(t *testing.T) {
	maj, min, patch := parseSemver("v1.2.3")
	if maj != 1 || min != 2 || patch != 3 {
		t.Errorf("expected 1.2.3, got %d.%d.%d", maj, min, patch)
	}

	maj, min, patch = parseSemver("0.3.0")
	if maj != 0 || min != 3 || patch != 0 {
		t.Errorf("expected 0.3.0, got %d.%d.%d", maj, min, patch)
	}
}

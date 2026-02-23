package strategy

import "testing"

func TestRegisterAndGet(t *testing.T) {
	strat, ok := Get("maker")
	if !ok {
		t.Fatal("expected maker to be registered")
	}
	if strat == nil {
		t.Fatal("expected non-nil strategy")
	}
}

func TestGetUnknown(t *testing.T) {
	_, ok := Get("nonexistent")
	if ok {
		t.Fatal("expected false for unknown strategy")
	}
}

func TestGetReturnsNewInstance(t *testing.T) {
	a, _ := Get("maker")
	b, _ := Get("maker")
	if a == b {
		t.Error("expected different instances per Get call")
	}
}

func TestList(t *testing.T) {
	names := List()
	if len(names) == 0 {
		t.Fatal("expected at least one registered strategy")
	}
	found := false
	for _, n := range names {
		if n == "maker" {
			found = true
		}
	}
	if !found {
		t.Error("expected maker in list")
	}
}

func TestListSorted(t *testing.T) {
	Register("aaa-test", func() Strategy { return NewMaker() })
	Register("zzz-test", func() Strategy { return NewMaker() })
	defer func() {
		delete(registry, "aaa-test")
		delete(registry, "zzz-test")
	}()

	names := List()
	for i := 1; i < len(names); i++ {
		if names[i] < names[i-1] {
			t.Errorf("list not sorted: %v", names)
			break
		}
	}
}

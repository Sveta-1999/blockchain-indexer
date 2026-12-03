package retry

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDoRetriesThenSucceeds(t *testing.T) {
	calls := 0
	err := Do(context.Background(), 5, time.Millisecond, func() error {
		calls++
		if calls < 3 {
			return errors.New("fake rpc error") // fail twice…
		}
		return nil // …then succeed
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

func TestDoGivesUp(t *testing.T) {
	fakeErr := errors.New("still down") // the error our fake RPC always returns
	calls := 0

	err := Do(context.Background(), 3, time.Millisecond, func() error {
		calls++
		return fakeErr // fail EVERY time
	})

	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
	if !errors.Is(err, fakeErr) {
		t.Fatalf("error %v does not wrap fakeErr", err)
	}
}

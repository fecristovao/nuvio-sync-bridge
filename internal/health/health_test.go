package health

import (
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	if Check(dir, now) == nil {
		t.Error("sem heartbeat deveria falhar")
	}
	if err := Beat(dir, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := Check(dir, now); err != nil {
		t.Error(err)
	}
	if Check(dir, now.Add(2*time.Minute)) == nil {
		t.Error("prazo vencido deveria falhar")
	}
}

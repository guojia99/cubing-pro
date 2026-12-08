package servermonitor

import (
	"context"
	"testing"
	"time"

	"github.com/guojia99/cubing-pro/src/internel/testutil"
)

func TestHistoryRetentionAndHostIsolation(t *testing.T) {
	db := testutil.OpenMySQL(t)
	m, err := New(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	other := &Monitor{db: db, hostname: "test-other-host"}
	ctx := t.Context()
	now := time.Now().UTC().Truncate(SampleInterval).Add(time.Minute + 123*time.Millisecond)
	old := now.Add(-Retention - 2*SampleInterval)
	boundary := now.Add(-Retention)
	older := now.Add(-2 * SampleInterval)
	olderCPU := 11.5
	currentCPU := 0.0
	duplicateCPU := 90.0

	save := func(monitor *Monitor, at time.Time, cpu *float64) {
		t.Helper()
		if err := monitor.record(ctx, Snapshot{SampledAt: at, Metrics: Metrics{CPUPercent: cpu, Disks: []Disk{}}}); err != nil {
			t.Fatal(err)
		}
	}
	save(other, old, nil)
	save(m, old, nil)
	save(m, boundary, nil)
	save(other, older, &olderCPU)
	save(m, older, &olderCPU)
	save(m, now, &currentCPU)
	save(m, now.Add(-time.Second), &duplicateCPU)

	var expired int64
	if err := db.Model(&serverMonitorSample{}).Where("sampled_at_ms < ?", boundary.UnixMilli()).Count(&expired).Error; err != nil || expired != 0 {
		t.Fatalf("expired rows = %d, err = %v", expired, err)
	}
	history, err := m.History(ctx, now, Retention)
	if err != nil {
		t.Fatal(err)
	}
	if history.Hostname != m.hostname || !history.From.Equal(boundary) || !history.To.Equal(now) || history.IntervalSeconds != 300 || len(history.Samples) != 3 {
		t.Fatalf("unexpected history: %+v", history)
	}
	for i, want := range []time.Time{boundary, older, now} {
		if got := history.Samples[i].SampledAt; got != want {
			t.Errorf("sample %d timestamp = %v, want %v", i, got, want)
		}
	}
	if history.Samples[0].CPUPercent != nil || history.Samples[2].CPUPercent == nil || *history.Samples[2].CPUPercent != currentCPU {
		t.Fatalf("expected missing CPU and a preserved zero sample, got %+v", history.Samples)
	}
	narrow, err := m.History(ctx, now.Add(-time.Second), time.Minute)
	if err != nil || narrow.Samples == nil || len(narrow.Samples) != 0 {
		t.Fatalf("expected a non-nil empty history before the current sample, got %+v, %v", narrow, err)
	}
	otherHistory, err := other.History(ctx, now, time.Hour)
	if err != nil || len(otherHistory.Samples) != 1 || !otherHistory.Samples[0].SampledAt.Equal(older) {
		t.Fatalf("unexpected other host history: %+v, %v", otherHistory, err)
	}
}

func TestMonitorSavesInitialSample(t *testing.T) {
	m, err := New(testutil.OpenMySQL(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		history, err := m.History(ctx, time.Now(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if len(history.Samples) > 0 {
			if db := history.Samples[0].BusinessDatabase; db == nil || db.SizeBytes == nil || *db.SizeBytes == 0 {
				t.Fatalf("expected MySQL table size in the initial sample, got %+v", db)
			}
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("initial sample was not recorded")
		}
	}
}

package servermonitor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	SampleInterval  = 5 * time.Minute
	Retention       = 14 * 24 * time.Hour
	databaseTimeout = 5 * time.Second
)

type Monitor struct {
	db       *gorm.DB
	wcaDB    func() *gorm.DB
	hostname string
}

type Snapshot struct {
	SampledAt time.Time `json:"sampledAt"`
	Metrics
}

type Current struct {
	Hostname string `json:"hostname"`
	Snapshot
}

type History struct {
	Hostname        string     `json:"hostname"`
	From            time.Time  `json:"from"`
	To              time.Time  `json:"to"`
	IntervalSeconds int        `json:"intervalSeconds"`
	Samples         []Snapshot `json:"samples"`
}

type serverMonitorSample struct {
	Hostname  string  `gorm:"primaryKey;size:255"`
	Bucket    int64   `gorm:"primaryKey;autoIncrement:false"`
	SampledMS int64   `gorm:"column:sampled_at_ms;not null;index"`
	Metrics   Metrics `gorm:"serializer:json;type:json;not null"`
}

func New(db *gorm.DB, wcaDB func() *gorm.DB) (*Monitor, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return nil, fmt.Errorf("read server hostname: %w", err)
	}
	if hostname == "" {
		return nil, errors.New("server hostname is empty")
	}
	if err := db.AutoMigrate(&serverMonitorSample{}); err != nil {
		return nil, fmt.Errorf("migrate server monitor samples: %w", err)
	}
	return &Monitor{db: db, wcaDB: wcaDB, hostname: hostname}, nil
}

func (m *Monitor) Current(ctx context.Context) Current {
	return Current{Hostname: m.hostname, Snapshot: m.collect(ctx)}
}

func (m *Monitor) History(ctx context.Context, until time.Time, window time.Duration) (History, error) {
	until = until.UTC().Truncate(time.Millisecond)
	from := until.Add(-window)
	result := History{
		Hostname:        m.hostname,
		From:            from,
		To:              until,
		IntervalSeconds: int(SampleInterval / time.Second),
		Samples:         make([]Snapshot, 0),
	}
	var rows []serverMonitorSample
	err := m.db.WithContext(ctx).
		Where("hostname = ? AND bucket >= ? AND bucket <= ? AND sampled_at_ms >= ? AND sampled_at_ms <= ?",
			m.hostname, sampleBucket(from), sampleBucket(until), from.UnixMilli(), until.UnixMilli()).
		Order("bucket ASC").Find(&rows).Error
	if err != nil {
		return History{}, err
	}
	for _, row := range rows {
		result.Samples = append(result.Samples, Snapshot{SampledAt: time.UnixMilli(row.SampledMS).UTC(), Metrics: row.Metrics})
	}
	return result, nil
}

func (m *Monitor) Run(ctx context.Context) {
	for ctx.Err() == nil {
		next := time.Now().Truncate(SampleInterval).Add(SampleInterval)
		snapshot := m.collect(ctx)
		if err := m.record(ctx, snapshot); err != nil && ctx.Err() == nil {
			log.Printf("[server monitor] %v", err)
		}
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (m *Monitor) record(ctx context.Context, snapshot Snapshot) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	row := serverMonitorSample{
		Hostname:  m.hostname,
		Bucket:    sampleBucket(snapshot.SampledAt),
		SampledMS: snapshot.SampledAt.UnixMilli(),
		Metrics:   snapshot.Metrics,
	}
	// Concurrent API processes on the same host share one sample per time bucket.
	err := m.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
	if err != nil {
		err = fmt.Errorf("save sample: %w", err)
	}
	cutoff := snapshot.SampledAt.Add(-Retention).UnixMilli()
	if clearErr := m.db.WithContext(ctx).Where("sampled_at_ms < ?", cutoff).Delete(&serverMonitorSample{}).Error; clearErr != nil {
		err = errors.Join(err, fmt.Errorf("delete expired samples: %w", clearErr))
	}
	return err
}

func sampleBucket(at time.Time) int64 {
	return at.Truncate(SampleInterval).Unix()
}

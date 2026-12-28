package ticker

import (
	"testing"
	"time"

	"gabe565.com/nightscout-menu-bar/internal/config"
	"gabe565.com/nightscout-menu-bar/internal/nightscout"
	"github.com/stretchr/testify/assert"
)

func TestNextFetch(t *testing.T) {
	t.Parallel()
	conf := config.Advanced{
		FetchDelay:       config.Duration{Duration: 30 * time.Second},
		FallbackInterval: config.Duration{Duration: 45 * time.Second},
	}
	fallback := conf.FallbackInterval.Duration

	tests := []struct {
		name     string
		age      time.Duration
		interval time.Duration
		want     time.Duration
	}{
		{"new reading", 0, 5 * time.Minute, 5*time.Minute + 30*time.Second},
		{"1m old", time.Minute, 5 * time.Minute, 4*time.Minute + 30*time.Second},
		{"overdue", 10 * time.Minute, 5 * time.Minute, fallback},
		{"clock slightly ahead", -time.Minute, 5 * time.Minute, 6*time.Minute + 30*time.Second},
		{"a year in the future", -365 * 24 * time.Hour, 5 * time.Minute, fallback},
		{"huge bucket", 0, 365 * 24 * time.Hour, fallback},
		{"negative bucket", 0, -365 * 24 * time.Hour, fallback},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			now := time.Now()
			got := nextFetch(&nightscout.Properties{
				Bgnow: nightscout.Reading{Mills: nightscout.Mills{Time: now.Add(-tt.age)}},
				Buckets: []nightscout.Reading{{
					FromMills: nightscout.Mills{Time: now},
					ToMills:   nightscout.Mills{Time: now.Add(tt.interval)},
				}},
			}, conf)
			assert.InDelta(t, tt.want, got, float64(time.Second))
		})
	}

	assert.Equal(t, fallback, nextFetch(&nightscout.Properties{}, conf))
}

package ticker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"gabe565.com/nightscout-menu-bar/internal/config"
	"gabe565.com/nightscout-menu-bar/internal/fetch"
	"gabe565.com/nightscout-menu-bar/internal/nightscout"
)

// maxReadingInterval is longer than any supported sensor waits between readings.
const maxReadingInterval = 15 * time.Minute

func (t *Ticker) beginFetch(ctx context.Context, render chan<- *nightscout.Properties) {
	go func() {
		t.fetchTicker = time.NewTicker(t.config.Data().Advanced.FallbackInterval.Duration)
		defer t.fetchTicker.Stop()

		for {
			next := t.Fetch(render)
			t.fetchTicker.Reset(next)
			slog.Debug("Scheduled next fetch", "in", next)

			select {
			case <-ctx.Done():
				return
			case <-t.fetchTicker.C:
			}
		}
	}()
}

func (t *Ticker) Fetch(render chan<- *nightscout.Properties) time.Duration {
	properties, err := t.fetch.Do(context.Background())
	if err != nil && !errors.Is(err, fetch.ErrNotModified) {
		t.bus <- err
	}
	data := t.config.Data()
	if properties != nil {
		if render != nil {
			render <- properties
		}
		t.socket.Write(properties)
		return nextFetch(properties, data.Advanced)
	}
	return data.Advanced.FallbackInterval.Duration
}

// nextFetch estimates when the next reading will be ready. The fallback interval is used
// if that's too far away, like when a reading was uploaded with the wrong time.
func nextFetch(properties *nightscout.Properties, conf config.Advanced) time.Duration {
	if len(properties.Buckets) != 0 {
		bucket := properties.Buckets[0]
		lastDiff := bucket.ToMills.Sub(bucket.FromMills.Time)
		untilRead := time.Until(properties.Bgnow.Mills.Add(lastDiff))
		if until := untilRead + conf.FetchDelay.Duration; until > 0 && untilRead <= maxReadingInterval {
			return until
		}
	}
	return conf.FallbackInterval.Duration
}

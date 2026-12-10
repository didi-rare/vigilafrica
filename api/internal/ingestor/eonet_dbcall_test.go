package ingestor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"vigilafrica/api/internal/models"
)

// Each event write has its own bound (developers-go.md §3.5; review round 2
// of the continental ingestion PR): one stalled statement must not spend the
// country's 4-minute work budget. deadlineRepo records, for each write, how
// long its context had left when the call began.
type deadlineRepo struct {
	*mockRepo
	upserts []time.Duration
	updates []time.Duration
}

func timeLeft(ctx context.Context) time.Duration {
	d, ok := ctx.Deadline()
	if !ok {
		return -1
	}
	return time.Until(d)
}

func (r *deadlineRepo) UpsertEvent(ctx context.Context, _ models.Event, _ string) error {
	r.upserts = append(r.upserts, timeLeft(ctx))
	return nil
}

func (r *deadlineRepo) UpdateEventMetadata(ctx context.Context, _ models.Event) (bool, error) {
	r.updates = append(r.updates, timeLeft(ctx))
	return true, nil
}

func checkBound(t *testing.T, what string, got []time.Duration) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("%d %s calls, want 1", len(got), what)
	}
	if got[0] <= 0 || got[0] > dbCallTimeout {
		t.Errorf("%s ran with %v left, want at most %v (its own bound, not the country's %v work budget)",
			what, got[0], dbCallTimeout, countryWorkBudget)
	}
}

func TestEventUpsertHasItsOwnTimeout(t *testing.T) {
	eonet := httptest.NewServer(closedQueryStub(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, okBody)
	}))
	t.Cleanup(eonet.Close)
	t.Cleanup(installTestServer(t, eonet))
	repo := &deadlineRepo{mockRepo: &mockRepo{}}

	if _, err := IngestWithBudget(context.Background(), repo, testCountry, NewRunBudget()); err != nil {
		t.Fatal(err)
	}
	checkBound(t, "UpsertEvent", repo.upserts)
}

func TestEventMetadataUpdateHasItsOwnTimeout(t *testing.T) {
	degradedWorld(t) // a polygon flood GDACS cannot verify: metadata-only update
	repo := &deadlineRepo{mockRepo: &mockRepo{}}

	if _, err := IngestWithBudget(context.Background(), repo, testCountry, NewRunBudget()); err != nil {
		t.Fatal(err)
	}
	checkBound(t, "UpdateEventMetadata", repo.updates)
}

package boundaries

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// TestLoaderClassifiesAttemptMarkerFailures: the attempt marker's database
// errors are classified like the load transaction's (SQLSTATE): a deadlock
// or dropped connection is transient, a constraint violation is not.
// Fail-proof: recording the marker's error unclassified makes the deadlock
// deterministic.
func TestLoaderClassifiesAttemptMarkerFailures(t *testing.T) {
	for _, tt := range []struct {
		code      string
		transient bool
	}{{"40P01", true}, {"08006", true}, {"23514", false}} {
		t.Run(tt.code, func(t *testing.T) {
			store := &markerFailStore{fakeStore: newFakeStore(), err: &pgconn.PgError{Code: tt.code, Message: "injected"}}
			l := NewLoader(parseManifest(t, hdxEntry("XA", twoStates(t))), store, nil, DefaultConfig(), quietLog())
			res, err := l.RunOnce(context.Background(), alwaysRenew)
			if err != nil || len(res.Failed) != 1 {
				t.Fatalf("failed %v err %v", res.Failed, err)
			}
			if got := store.sources["XA"].FailedTransient; got != tt.transient {
				t.Errorf("SQLSTATE %s on the attempt marker recorded transient=%v, want %v", tt.code, got, tt.transient)
			}
		})
	}
}

type markerFailStore struct {
	*fakeStore
	err error
}

func (s *markerFailStore) RecordBoundaryAttempt(context.Context, string, string, time.Time) error {
	return fmt.Errorf("failed to record boundary attempt: %w", s.err)
}

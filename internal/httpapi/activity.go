package httpapi

import (
	"context"

	"github.com/minhducnguyen189/dctri/internal/activity"
)

// ActivityRecorder writes the activity log (story 019).
type ActivityRecorder interface {
	Record(ctx context.Context, e activity.Entry) error
}

package kubernetes

import (
	"context"
	"errors"
	"net/http"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/util/wait"

	"github.com/sntns/nemo/next/pkg/driver"
)

// pollCluster calls condition at once, then at each interval, until condition
// returns true or the cluster refuses its request.
//
// condition returns no error but those of the client of the cluster. It keeps
// any other result in a variable and returns true. Another error would be taken for
// a cluster that does not answer, and the poll would not end.
//
// If the cluster does not answer, pollCluster tries again, because the
// installer keeps running. If ctx ends while the cluster does not answer, the
// error is the last one of the cluster. If ctx ends with the cause
// driver.ErrStopTimeout, the error is driver.ErrStopTimeout.
func pollCluster(ctx context.Context, interval time.Duration, condition func() (bool, error)) error {
	var lastTransientError error
	err := wait.PollUntilContextCancel(ctx, interval, true, func(context.Context) (bool, error) {
		isDone, err := condition()
		if isTransientError(err) {
			lastTransientError = err
			return false, nil
		}
		lastTransientError = nil
		return isDone, err
	})
	if lastTransientError != nil {
		return lastTransientError
	}
	if errors.Is(err, context.DeadlineExceeded) && errors.Is(context.Cause(ctx), driver.ErrStopTimeout) {
		return driver.ErrStopTimeout
	}
	return err
}

// isTransientError reports whether the same request may succeed a moment later:
// the cluster did not answer, or it answered that it cannot answer now. An error
// that does not come from the cluster is transient, whatever it is. So is the end
// of the context of the request.
func isTransientError(err error) bool {
	if err == nil {
		return false
	}
	var clusterAnswer apierrors.APIStatus
	if !errors.As(err, &clusterAnswer) {
		return true
	}
	return clusterAnswer.Status().Code >= http.StatusInternalServerError || apierrors.IsTooManyRequests(err)
}

// isAccessDenied reports whether the cluster refused the request of nemo: its
// token has expired, or its account does not have the right.
func isAccessDenied(err error) bool {
	return apierrors.IsUnauthorized(err) || apierrors.IsForbidden(err)
}

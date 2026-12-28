package s3

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// loginProvider says how to give a login when the SDK finds none. The error of the SDK is
// the one of the last place where it looks, a server that only the machines of AWS have.
type loginProvider struct {
	provider aws.CredentialsProvider
}

func (p loginProvider) Retrieve(ctx context.Context) (aws.Credentials, error) {
	credentials, err := p.provider.Retrieve(ctx)
	if err != nil {
		return aws.Credentials{}, &loginError{err: err}
	}
	return credentials, nil
}

type loginError struct {
	err error
}

func (e *loginError) Error() string {
	return fmt.Sprintf("no valid login for AWS: set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, set AWS_PROFILE, or log in again (%s)", e.err)
}

func (e *loginError) Unwrap() error {
	return e.err
}

// explainError returns what S3 answered, without what the SDK adds to it: the name of the
// call, the number of attempts and empty identifiers. The error is ErrRefused if S3 refused
// the call.
func explainError(err error) error {
	var loginFailure *loginError
	if errors.As(err, &loginFailure) {
		return loginFailure
	}

	statusCode := getStatusCode(err)
	var apiError smithy.APIError
	if statusCode != 0 && errors.As(err, &apiError) {
		answer := fmt.Errorf("S3 answers %d %s: %s", statusCode, apiError.ErrorCode(), apiError.ErrorMessage())
		bucketRegion := getBucketRegion(err)
		if statusCode == http.StatusMovedPermanently && bucketRegion != "" {
			answer = fmt.Errorf("the bucket is in the region %s: %w", bucketRegion, answer)
		}
		switch {
		case statusCode == http.StatusPreconditionFailed, statusCode == http.StatusConflict:
			// The object already exists: CreateObject has its own error for this.
			return answer
		case statusCode < http.StatusInternalServerError:
			return errdefs.Errorf(ErrRefused, "%w", answer)
		}
		return answer
	}

	var canceledError *smithy.CanceledError
	if errors.As(err, &canceledError) {
		return canceledError.Err
	}
	var sendError *smithyhttp.RequestSendError
	if errors.As(err, &sendError) {
		return sendError.Err
	}
	return err
}

func hasErrorCode(err error, code string) bool {
	var apiError smithy.APIError
	return errors.As(err, &apiError) && apiError.ErrorCode() == code
}

// getStatusCode returns the HTTP status of the answer, or 0 if there is no answer.
func getStatusCode(err error) int {
	var responseError *smithyhttp.ResponseError
	if !errors.As(err, &responseError) {
		return 0
	}
	return responseError.HTTPStatusCode()
}

// getBucketRegion returns the region that S3 gives with an answer, or an empty text.
func getBucketRegion(err error) string {
	var responseError *smithyhttp.ResponseError
	if !errors.As(err, &responseError) || responseError.HTTPResponse() == nil {
		return ""
	}
	return responseError.HTTPResponse().Header.Get("X-Amz-Bucket-Region")
}

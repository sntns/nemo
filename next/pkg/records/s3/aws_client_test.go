package s3

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// setAWSEnvironment gives a login to the SDK of AWS, which then reads nothing of this
// machine.
func setAWSEnvironment(t *testing.T) {
	t.Helper()
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if strings.HasPrefix(name, "AWS_") {
			t.Setenv(name, "")
		}
	}
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "credentials"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIAEXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "s3cr3t-of-nemo")
}

func openStore(t *testing.T, rawLocation string) (records.Store, error) {
	t.Helper()
	location, err := records.ParseLocation(rawLocation)
	if err != nil {
		t.Fatal(err)
	}
	return Open(location)
}

// newServerStore returns a store whose bucket is this server.
func newServerStore(t *testing.T, serve http.HandlerFunc) records.Store {
	t.Helper()
	recordsStore, err := openStore(t, startServer(t, serve))
	if err != nil {
		t.Fatal(err)
	}
	return recordsStore
}

// startServer starts a server that plays S3, and returns the location of the records on it.
func startServer(t *testing.T, serve http.HandlerFunc) (rawLocation string) {
	t.Helper()
	setAWSEnvironment(t)
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	server := httptest.NewServer(serve)
	t.Cleanup(server.Close)
	// The SDK puts the bucket in the path if the host is an IP address, whatever
	// use_path_style is.
	serverURL := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	return "s3://example-state/nemo/shop?region=eu-west-3&use_path_style=true&endpoint=" + url.QueryEscape(serverURL)
}

func answerError(response http.ResponseWriter, statusCode int, code, message string) {
	response.Header().Set("Content-Type", "application/xml")
	response.WriteHeader(statusCode)
	_, _ = io.WriteString(response, "<Error><Code>"+code+"</Code><Message>"+message+"</Message></Error>")
}

func TestRequests(t *testing.T) {
	var requests []string
	recordsStore := newServerStore(t, func(response http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Error(err)
		}
		requests = append(requests, request.Method+" "+request.URL.Path+" "+request.Header.Get("If-None-Match")+" "+string(body))
		if !strings.Contains(request.Header.Get("Authorization"), "/eu-west-3/s3/aws4_request") {
			t.Errorf("expected a signature for the region eu-west-3, got %s", request.Header.Get("Authorization"))
		}
		if contentType := request.Header.Get("Content-Type"); request.Method == http.MethodPut && contentType != "application/json" {
			t.Errorf("expected the content type application/json, got %q", contentType)
		}
		// Many servers that are compatible with S3 refuse the checksums of AWS.
		for name := range request.Header {
			if strings.HasPrefix(strings.ToLower(name), "x-amz-checksum") || strings.EqualFold(name, "x-amz-sdk-checksum-algorithm") {
				t.Errorf("expected no checksum of AWS, got %s", name)
			}
		}
	})

	if err := recordsStore.Put(t.Context(), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if _, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := recordsStore.Delete(t.Context()); err != nil {
		t.Fatal(err)
	}

	expectedRequests := []string{
		"PUT /example-state/nemo/shop/stack.json  {}",
		`PUT /example-state/nemo/shop/stack.json.lock * {"id":"1","operation":"","who":"","version":"","created":"0001-01-01T00:00:00Z"}`,
		"DELETE /example-state/nemo/shop/stack.json  ",
	}
	if !slices.Equal(requests, expectedRequests) {
		t.Errorf("expected the requests\n%s\ngot\n%s", strings.Join(expectedRequests, "\n"), strings.Join(requests, "\n"))
	}
}

func TestGetErrors(t *testing.T) {
	tests := []struct {
		name          string
		statusCode    int
		code          string
		header        http.Header
		isNotFound    bool
		expectedError string
	}{
		{name: "no object", statusCode: http.StatusNotFound, code: "NoSuchKey", isNotFound: true},
		{name: "no bucket", statusCode: http.StatusNotFound, code: "NoSuchBucket", expectedError: "NoSuchBucket"},
		{name: "denied", statusCode: http.StatusForbidden, code: "AccessDenied", expectedError: "AccessDenied"},
		{
			name:          "bucket of another region",
			statusCode:    http.StatusMovedPermanently,
			code:          "PermanentRedirect",
			header:        http.Header{"X-Amz-Bucket-Region": []string{"us-east-2"}},
			expectedError: "the bucket is in the region us-east-2",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			recordsStore := newServerStore(t, func(response http.ResponseWriter, _ *http.Request) {
				for name, values := range tc.header {
					response.Header()[name] = values
				}
				answerError(response, tc.statusCode, tc.code, "no")
			})

			_, err := recordsStore.Get(t.Context())

			if err == nil || errdefs.IsNotFound(err) != tc.isNotFound {
				t.Fatalf("expected an ErrNotFound: %t, got %v", tc.isNotFound, err)
			}
			if !strings.Contains(err.Error(), "s3://example-state/nemo/shop/stack.json") || !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected the name of the object and %q in the error, got %v", tc.expectedError, err)
			}
			if strings.Contains(err.Error(), "s3cr3t") {
				t.Errorf("expected no secret in the error, got %v", err)
			}
		})
	}
}

// S3 answers 412 if the lock exists, and 409 if another nemo is writing it.
func TestLockConflicts(t *testing.T) {
	tests := []struct {
		statusCode int
		code       string
	}{
		{statusCode: http.StatusPreconditionFailed, code: "PreconditionFailed"},
		{statusCode: http.StatusConflict, code: "ConditionalRequestConflict"},
	}
	for _, tc := range tests {
		t.Run(tc.code, func(t *testing.T) {
			recordsStore := newServerStore(t, func(response http.ResponseWriter, request *http.Request) {
				if request.Method == http.MethodGet {
					answerError(response, http.StatusNotFound, "NoSuchKey", "no")
					return
				}
				answerError(response, tc.statusCode, tc.code, "no")
			})

			_, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "1"})

			if !errors.Is(err, errdefs.ErrLocked) {
				t.Errorf("expected an ErrLocked, got %v", err)
			}
		})
	}
}

// The list comes in pages.
func TestListStacksPages(t *testing.T) {
	recordsStore := newServerStore(t, func(response http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		if prefix := query.Get("prefix"); prefix != "nemo/shop/" {
			t.Errorf("expected the prefix nemo/shop/, got %q", prefix)
		}
		response.Header().Set("Content-Type", "application/xml")
		if query.Get("continuation-token") == "" {
			_, _ = io.WriteString(response, "<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken>"+
				"<Contents><Key>nemo/shop/shop-old/stack.json</Key></Contents></ListBucketResult>")
			return
		}
		_, _ = io.WriteString(response, "<ListBucketResult><IsTruncated>false</IsTruncated>"+
			"<Contents><Key>nemo/shop/shop/stack.json</Key></Contents></ListBucketResult>")
	})

	stackNames, err := recordsStore.(records.StackLister).ListStacks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if expected := []string{"shop", "shop-old"}; !slices.Equal(stackNames, expected) {
		t.Errorf("expected %q, got %q", expected, stackNames)
	}
}

func TestOpenErrors(t *testing.T) {
	tests := []struct {
		name          string
		rawLocation   string
		expectedError string
	}{
		{
			name:          "no region",
			rawLocation:   "s3://example-state/nemo",
			expectedError: "the region is required: add ?region=REGION to the location, or set AWS_REGION",
		},
		{
			name:          "unknown profile",
			rawLocation:   "s3://example-state/nemo?region=eu-west-3&profile=nobody",
			expectedError: "nobody",
		},
		{
			name:          "unknown setting",
			rawLocation:   "s3://example-state/nemo?regoin=eu-west-3",
			expectedError: `unknown setting "regoin"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setAWSEnvironment(t)
			_, err := openStore(t, tc.rawLocation)
			if !errors.Is(err, errdefs.ErrInvalid) || !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected an ErrInvalid with %q, got %v", tc.expectedError, err)
			}
		})
	}
}

func TestOpenWithRegionOfTheEnvironment(t *testing.T) {
	setAWSEnvironment(t)
	t.Setenv("AWS_REGION", "eu-west-3")
	if _, err := openStore(t, "s3://example-state/nemo"); err != nil {
		t.Fatal(err)
	}
}

// Every call says that it failed, and on what.
func TestCallErrors(t *testing.T) {
	calls := []struct {
		name string
		run  func(t *testing.T, recordsStore records.Store) error
	}{
		{
			name: "Get",
			run: func(t *testing.T, recordsStore records.Store) error {
				_, err := recordsStore.Get(t.Context())
				return err
			},
		},
		{
			name: "Put",
			run: func(t *testing.T, recordsStore records.Store) error {
				return recordsStore.Put(t.Context(), []byte("{}"))
			},
		},
		{
			name: "Delete",
			run: func(t *testing.T, recordsStore records.Store) error {
				return recordsStore.Delete(t.Context())
			},
		},
		{
			name: "Lock",
			run: func(t *testing.T, recordsStore records.Store) error {
				_, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "1"})
				return err
			},
		},
		{
			name: "Unlock",
			run: func(t *testing.T, recordsStore records.Store) error {
				return recordsStore.Unlock(t.Context(), "1")
			},
		},
		{
			name: "ListStacks",
			run: func(t *testing.T, recordsStore records.Store) error {
				_, err := recordsStore.(records.StackLister).ListStacks(t.Context())
				return err
			},
		},
	}
	answers := []struct {
		statusCode    int
		code          string
		expectedError string
	}{
		{statusCode: http.StatusForbidden, code: "AccessDenied", expectedError: ": S3 answers 403 AccessDenied: no"},
		{statusCode: http.StatusNotFound, code: "NoSuchBucket", expectedError: ": S3 answers 404 NoSuchBucket: no"},
		{statusCode: http.StatusMovedPermanently, code: "PermanentRedirect", expectedError: ": the bucket is in the region us-east-2: S3 answers 301 PermanentRedirect: no"},
		{statusCode: http.StatusServiceUnavailable, code: "SlowDown", expectedError: ": S3 answers 503 SlowDown: no"},
	}
	for _, call := range calls {
		for _, answer := range answers {
			t.Run(call.name+" "+answer.code, func(t *testing.T) {
				recordsStore := newServerStore(t, func(response http.ResponseWriter, _ *http.Request) {
					response.Header().Set("X-Amz-Bucket-Region", "us-east-2")
					answerError(response, answer.statusCode, answer.code, "no")
				})

				err := call.run(t, recordsStore)

				if err == nil || errdefs.IsNotFound(err) || errors.Is(err, errdefs.ErrLocked) {
					t.Fatalf("expected the error of S3, got %v", err)
				}
				if !strings.Contains(err.Error(), "s3://example-state/nemo/shop") || !strings.Contains(err.Error(), answer.expectedError) {
					t.Errorf("expected the place and %q in the error, got %v", answer.expectedError, err)
				}
			})
		}
	}
}

func TestGetWholeDocument(t *testing.T) {
	t.Run("sent in parts", func(t *testing.T) {
		recordsStore := newServerStore(t, func(response http.ResponseWriter, _ *http.Request) {
			// nemo does not check it: several servers send another one.
			response.Header().Set("X-Amz-Checksum-Crc32", "AAAAAA==")
			_, _ = io.WriteString(response, `{"name":`)
			response.(http.Flusher).Flush()
			_, _ = io.WriteString(response, `"shop"}`)
		})
		document, err := recordsStore.Get(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if string(document) != `{"name":"shop"}` {
			t.Errorf("expected the whole document, got %s", document)
		}
	})

	t.Run("cut", func(t *testing.T) {
		recordsStore := newServerStore(t, func(response http.ResponseWriter, _ *http.Request) {
			response.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(response, `{"name":`)
		})
		if document, err := recordsStore.Get(t.Context()); err == nil {
			t.Errorf("expected an error, got the document %s", document)
		}
	})
}

// AWS answers 204, other servers may answer that there is no such object.
func TestDeleteMissingObject(t *testing.T) {
	recordsStore := newServerStore(t, func(response http.ResponseWriter, _ *http.Request) {
		answerError(response, http.StatusNotFound, "NoSuchKey", "no")
	})
	if err := recordsStore.Delete(t.Context()); err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

// The person stops the command while S3 creates the lock: nemo must know that it has it.
func TestLockWhenInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var lockContent []byte
	recordsStore := newServerStore(t, func(response http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodPut {
			lockContent, _ = io.ReadAll(request.Body)
			cancel()
			<-request.Context().Done()
			return
		}
		_, _ = response.Write(lockContent)
	})

	lockID, err := recordsStore.Lock(ctx, records.LockInfo{ID: "1"})
	if err != nil || lockID != "1" {
		t.Errorf("expected the lock 1, got %q and %v", lockID, err)
	}
}

func TestBucketInTheHost(t *testing.T) {
	setAWSEnvironment(t)
	for _, usePathStyle := range []bool{true, false} {
		client, err := newAWSClient(t.Context(), Config{
			Bucket:       "example-state",
			Region:       "eu-west-3",
			Endpoint:     "https://s3.example.com",
			UsePathStyle: usePathStyle,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := client.s3Client.Options().UsePathStyle; got != usePathStyle {
			t.Errorf("expected the bucket in the path: %t, got %t", usePathStyle, got)
		}
	}
}

// Without a login, no request is sent.
func TestCallsWithoutLogin(t *testing.T) {
	rawLocation := startServer(t, func(http.ResponseWriter, *http.Request) {
		t.Error("expected no request")
	})
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	recordsStore, err := openStore(t, rawLocation)
	if err != nil {
		t.Fatal(err)
	}

	_, getError := recordsStore.Get(t.Context())
	_, lockError := recordsStore.Lock(t.Context(), records.LockInfo{ID: "1"})

	for _, err := range []error{getError, lockError} {
		if err == nil || !strings.Contains(err.Error(), "no valid login for AWS: set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, set AWS_PROFILE, or log in again") {
			t.Errorf("expected how to give a login, got %v", err)
		}
	}
	if strings.Contains(lockError.Error(), "unlock") {
		t.Errorf("expected nothing about a lock that was not created, got %v", lockError)
	}
	if strings.Count(lockError.Error(), "no valid login") != 1 {
		t.Errorf("expected one search of a login, because it takes seconds, got %v", lockError)
	}
}

func TestServerThatDoesNotAnswer(t *testing.T) {
	connectionRefused := syscall.ECONNREFUSED
	if runtime.GOOS == "windows" {
		connectionRefused = 10061 // WSAECONNREFUSED
	}
	setAWSEnvironment(t)
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	recordsStore, err := openStore(t, "s3://example-state/nemo/shop?region=eu-west-3&endpoint="+url.QueryEscape(server.URL))
	if err != nil {
		t.Fatal(err)
	}

	_, err = recordsStore.Get(t.Context())

	if !errors.Is(err, connectionRefused) || strings.Contains(err.Error(), "RequestID") {
		t.Errorf("expected only that the connection is refused, got %v", err)
	}
}

// The SDK sends its own checksums to AWS. Many other servers refuse them.
func TestChecksums(t *testing.T) {
	tests := []struct {
		name             string
		endpoint         string
		endpointVariable string
		expected         aws.RequestChecksumCalculation
	}{
		{name: "AWS", expected: aws.RequestChecksumCalculationWhenSupported},
		{name: "endpoint of the location", endpoint: "https://s3.example.com", expected: aws.RequestChecksumCalculationWhenRequired},
		{name: "endpoint of the environment", endpointVariable: "https://s3.example.com", expected: aws.RequestChecksumCalculationWhenRequired},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setAWSEnvironment(t)
			if tc.endpointVariable != "" {
				t.Setenv("AWS_ENDPOINT_URL_S3", tc.endpointVariable)
			}
			client, err := newAWSClient(t.Context(), Config{
				Bucket:   "example-state",
				Region:   "eu-west-3",
				Endpoint: tc.endpoint,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := client.s3Client.Options().RequestChecksumCalculation; got != tc.expected {
				t.Errorf("expected %v, got %v", tc.expected, got)
			}
		})
	}
}

// S3 may have created the lock before it failed: nemo must look for it.
func TestLockWhenS3Fails(t *testing.T) {
	var lockContent []byte
	recordsStore := newServerStore(t, func(response http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodPut {
			lockContent, _ = io.ReadAll(request.Body)
			answerError(response, http.StatusInternalServerError, "InternalError", "no")
			return
		}
		_, _ = response.Write(lockContent)
	})

	lockID, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "1"})
	if err != nil || lockID != "1" {
		t.Errorf("expected the lock 1, got %q and %v", lockID, err)
	}
}

// S3 does not say that an object is missing to a login that may not list the bucket.
func TestGetWithoutListPermission(t *testing.T) {
	recordsStore := newServerStore(t, func(response http.ResponseWriter, _ *http.Request) {
		answerError(response, http.StatusForbidden, "AccessDenied", "no")
	})
	_, err := recordsStore.Get(t.Context())
	if err == nil || !strings.Contains(err.Error(), "s3:ListBucket") {
		t.Errorf("expected the permission to give, got %v", err)
	}
}

func TestGetWhenInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	recordsStore := newServerStore(t, func(_ http.ResponseWriter, request *http.Request) {
		cancel()
		<-request.Context().Done()
	})

	_, err := recordsStore.Get(ctx)

	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "RequestID") {
		t.Errorf("expected only that the command is canceled, got %v", err)
	}
}

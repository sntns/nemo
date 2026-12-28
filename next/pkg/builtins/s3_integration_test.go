//go:build integration

package builtins_test

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/builtins"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/recordstest"
)

// These tests run a server that is compatible with S3 on the Docker of DOCKER_HOST, on
// the port NEMO_S3_PORT of localhost, 7070 by default.

const (
	s3Image     = "ghcr.io/versity/versitygw:v1.12.0"
	s3Region    = "eu-west-3"
	s3AccessKey = "nemo"
	s3SecretKey = "s3cr3t-of-nemo"
	s3Bucket    = "example-state"
)

// startS3 starts a server that has an empty bucket, gives its login to the SDK of AWS, and
// returns its URL.
func startS3(t *testing.T) (serverURL string) {
	t.Helper()
	port := os.Getenv("NEMO_S3_PORT")
	if port == "" {
		port = "7070"
	}
	serverURL = "http://localhost:" + port

	dockerClient, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatal(err)
	}
	createdContainer, err := dockerClient.ContainerCreate(t.Context(), client.ContainerCreateOptions{
		Name: "nemo-test-s3",
		Config: &container.Config{
			Image:      s3Image,
			Entrypoint: []string{"sh", "-c"},
			Cmd:        []string{"mkdir /bucket-of-tests && exec versitygw --port :7070 --region " + s3Region + " --health /health posix /bucket-of-tests"},
			Env: []string{
				"ROOT_ACCESS_KEY=" + s3AccessKey,
				"ROOT_SECRET_KEY=" + s3SecretKey,
			},
		},
		HostConfig: &container.HostConfig{
			PortBindings: network.PortMap{
				network.MustParsePort("7070/tcp"): []network.PortBinding{
					{HostIP: netip.IPv4Unspecified(), HostPort: port},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := dockerClient.ContainerRemove(context.Background(), createdContainer.ID, client.ContainerRemoveOptions{
			Force:         true,
			RemoveVolumes: true,
		})
		if err != nil {
			t.Error(err)
		}
	})
	_, err = dockerClient.ContainerStart(t.Context(), createdContainer.ID, client.ContainerStartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitForS3(t, serverURL)

	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "credentials"))
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_ACCESS_KEY_ID", s3AccessKey)
	t.Setenv("AWS_SECRET_ACCESS_KEY", s3SecretKey)
	awsSettings, err := awsconfig.LoadDefaultConfig(t.Context(), awsconfig.WithRegion(s3Region))
	if err != nil {
		t.Fatal(err)
	}
	s3Client := awss3.NewFromConfig(awsSettings, func(options *awss3.Options) {
		options.BaseEndpoint = aws.String(serverURL)
		options.UsePathStyle = true
	})
	_, err = s3Client.CreateBucket(t.Context(), &awss3.CreateBucketInput{
		Bucket: aws.String(s3Bucket),
		CreateBucketConfiguration: &s3types.CreateBucketConfiguration{
			LocationConstraint: s3types.BucketLocationConstraint(s3Region),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return serverURL
}

func waitForS3(t *testing.T, serverURL string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		response, err := http.Get(serverURL + "/health")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the S3 server does not answer: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// openS3Records opens a store as nemo does.
func openS3Records(t *testing.T, serverURL, bucket, prefix string) records.Store {
	t.Helper()
	location, err := records.ParseLocation("s3://" + bucket + "/" + prefix + "?use_path_style=true&region=" + s3Region + "&endpoint=" + url.QueryEscape(serverURL))
	if err != nil {
		t.Fatal(err)
	}
	recordsStore, err := builtins.Plugins().Records.Open(location)
	if err != nil {
		t.Fatal(err)
	}
	return recordsStore
}

func TestS3Records(t *testing.T) {
	serverURL := startS3(t)

	t.Run("suite", func(t *testing.T) {
		placeCount := 0
		recordstest.RunStoreSuite(t, func(t *testing.T) func() records.Store {
			placeCount++
			prefix := "suite/" + strconv.Itoa(placeCount)
			return func() records.Store { return openS3Records(t, serverURL, s3Bucket, prefix) }
		})
	})

	t.Run("list of the stacks", func(t *testing.T) {
		for _, stackName := range []string{"shop", "blog"} {
			if err := openS3Records(t, serverURL, s3Bucket, "nemo/"+stackName).Put(t.Context(), []byte("{}")); err != nil {
				t.Fatal(err)
			}
		}
		stackNames, err := openS3Records(t, serverURL, s3Bucket, "nemo").(records.StackLister).ListStacks(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if expected := []string{"blog", "shop"}; !slices.Equal(stackNames, expected) {
			t.Errorf("expected %q, got %q", expected, stackNames)
		}
	})

	t.Run("bucket that does not exist", func(t *testing.T) {
		_, err := openS3Records(t, serverURL, "no-such-bucket", "nemo/shop").Get(t.Context())
		if err == nil || errdefs.IsNotFound(err) || !strings.Contains(err.Error(), "NoSuchBucket") {
			t.Errorf("expected that the bucket does not exist, got %v", err)
		}
	})

	t.Run("wrong secret key", func(t *testing.T) {
		t.Setenv("AWS_SECRET_ACCESS_KEY", "another-s3cr3t")
		recordsStore := openS3Records(t, serverURL, s3Bucket, "nemo/shop")
		_, err := recordsStore.Get(t.Context())
		if err == nil || errdefs.IsNotFound(err) || strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("expected a refusal without the secret key, got %v", err)
		}
		_, err = recordsStore.Lock(t.Context(), records.LockInfo{ID: "1"})
		if err == nil || errors.Is(err, errdefs.ErrLocked) {
			t.Errorf("expected a refusal, and not a lock of another nemo, got %v", err)
		}
	})
}

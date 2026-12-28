//go:build integration

package s3

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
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

	"github.com/sntns/nemo/next/internal/testutil"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/recordstest"
)

const (
	// serverImage is versitygw v1.12.0, a server that is compatible with S3.
	serverImage    = "ghcr.io/versity/versitygw@sha256:6c597c8e9f7aa4ea25ebc1c414349949d1b385a08eac84705e1ec2a876bb8158"
	serverRegion   = "eu-west-3"
	serverUser     = "nemo"
	serverPassword = "s3cr3t-of-nemo"
	testBucket     = "example-state"
)

// startS3 starts a server that has an empty bucket, gives its login to the SDK of AWS, and
// returns its URL.
func startS3(t *testing.T) (serverURL string) {
	t.Helper()
	localClient, err := testutil.NewLocalDockerClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = localClient.Close() })
	if err := testutil.PullMissingImage(t.Context(), localClient, serverImage); err != nil {
		t.Fatal(err)
	}
	serverPort := network.MustParsePort("7070/tcp")
	serverCommand := "mkdir /buckets && exec timeout " + testutil.MaxContainerSeconds +
		" versitygw --port :7070 --region " + serverRegion + " --health /health posix /buckets"
	createdContainer, err := localClient.ContainerCreate(t.Context(), client.ContainerCreateOptions{
		Config: &container.Config{
			Image:      serverImage,
			Entrypoint: []string{"sh", "-c"},
			Cmd:        []string{serverCommand},
			Env: []string{
				"ROOT_ACCESS_KEY=" + serverUser,
				"ROOT_SECRET_KEY=" + serverPassword,
			},
			Labels: map[string]string{"io.nemo.test": "s3"},
		},
		HostConfig: &container.HostConfig{
			AutoRemove: true,
			PortBindings: network.PortMap{
				serverPort: {{HostIP: netip.MustParseAddr("127.0.0.1")}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := localClient.ContainerRemove(context.Background(), createdContainer.ID, client.ContainerRemoveOptions{
			Force:         true,
			RemoveVolumes: true,
		})
		if err != nil && !errdefs.IsNotFound(err) {
			t.Error(err)
		}
	})
	if _, err := localClient.ContainerStart(t.Context(), createdContainer.ID, client.ContainerStartOptions{}); err != nil {
		t.Fatal(err)
	}
	inspected, err := localClient.ContainerInspect(t.Context(), createdContainer.ID, client.ContainerInspectOptions{})
	if err != nil {
		t.Fatalf("the S3 server ended as soon as it started: %v", err)
	}
	publishedPorts := inspected.Container.NetworkSettings.Ports[serverPort]
	if len(publishedPorts) == 0 {
		t.Fatal("the S3 server has no published port")
	}
	serverURL = "http://127.0.0.1:" + publishedPorts[0].HostPort
	waitForS3(t, serverURL)

	setAWSEnvironment(t)
	t.Setenv("AWS_ACCESS_KEY_ID", serverUser)
	t.Setenv("AWS_SECRET_ACCESS_KEY", serverPassword)
	awsSettings, err := awsconfig.LoadDefaultConfig(t.Context(), awsconfig.WithRegion(serverRegion))
	if err != nil {
		t.Fatal(err)
	}
	s3Client := awss3.NewFromConfig(awsSettings, func(options *awss3.Options) {
		options.BaseEndpoint = aws.String(serverURL)
		options.UsePathStyle = true
	})
	_, err = s3Client.CreateBucket(t.Context(), &awss3.CreateBucketInput{
		Bucket: aws.String(testBucket),
		CreateBucketConfiguration: &s3types.CreateBucketConfiguration{
			LocationConstraint: s3types.BucketLocationConstraint(serverRegion),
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

// openServerStore opens a store of the server, as nemo does.
func openServerStore(t *testing.T, serverURL, bucket, prefix string) records.Store {
	t.Helper()
	location, err := records.ParseLocation("s3://" + bucket + "/" + prefix + "?use_path_style=true&region=" + serverRegion + "&endpoint=" + url.QueryEscape(serverURL))
	if err != nil {
		t.Fatal(err)
	}
	recordsStore, err := Open(location)
	if err != nil {
		t.Fatal(err)
	}
	return recordsStore
}

func TestStoreOnServer(t *testing.T) {
	serverURL := startS3(t)

	t.Run("suite", func(t *testing.T) {
		placeCount := 0
		recordstest.RunStoreSuite(t, func(t *testing.T) func() records.Store {
			placeCount++
			prefix := "suite/" + strconv.Itoa(placeCount)
			return func() records.Store { return openServerStore(t, serverURL, testBucket, prefix) }
		})
	})

	t.Run("list of the stacks", func(t *testing.T) {
		for _, stackName := range []string{"shop", "blog"} {
			if err := openServerStore(t, serverURL, testBucket, "nemo/"+stackName).Put(t.Context(), []byte("{}")); err != nil {
				t.Fatal(err)
			}
		}
		stackNames, err := openServerStore(t, serverURL, testBucket, "nemo").(records.StackLister).ListStacks(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if expected := []string{"blog", "shop"}; !slices.Equal(stackNames, expected) {
			t.Errorf("expected %q, got %q", expected, stackNames)
		}
	})

	t.Run("bucket that does not exist", func(t *testing.T) {
		_, err := openServerStore(t, serverURL, "no-such-bucket", "nemo/shop").Get(t.Context())
		if err == nil || errdefs.IsNotFound(err) || !strings.Contains(err.Error(), "NoSuchBucket") {
			t.Errorf("expected that the bucket does not exist, got %v", err)
		}
	})

	t.Run("wrong secret key", func(t *testing.T) {
		t.Setenv("AWS_SECRET_ACCESS_KEY", "another-s3cr3t")
		recordsStore := openServerStore(t, serverURL, testBucket, "nemo/shop")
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

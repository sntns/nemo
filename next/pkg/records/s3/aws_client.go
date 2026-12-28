package s3

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/logging"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

var _ Client = (*awsClient)(nil)

// awsClient is the Client of a real bucket, at AWS or on a server that is compatible
// with S3.
type awsClient struct {
	s3Client *awss3.Client
	bucket   string
}

// newAWSClient reads the settings of AWS on this machine, as the other tools of AWS do:
// the environment, then ~/.aws. It does not connect to the bucket.
func newAWSClient(ctx context.Context, config Config) (*awsClient, error) {
	loadOptions := []func(*awsconfig.LoadOptions) error{
		// The SDK would write its warnings to the standard error.
		awsconfig.WithLogger(logging.Nop{}),
	}
	if config.Region != "" {
		loadOptions = append(loadOptions, awsconfig.WithRegion(config.Region))
	}
	if config.Profile != "" {
		loadOptions = append(loadOptions, awsconfig.WithSharedConfigProfile(config.Profile))
	}
	awsSettings, err := awsconfig.LoadDefaultConfig(ctx, loadOptions...)
	if err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	if awsSettings.Region == "" {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "the region is required: add ?region=REGION to the location, or set AWS_REGION")
	}
	awsSettings.Credentials = loginProvider{provider: awsSettings.Credentials}

	s3Client := awss3.NewFromConfig(awsSettings, func(options *awss3.Options) {
		if config.Endpoint != "" {
			options.BaseEndpoint = aws.String(config.Endpoint)
		}
		options.UsePathStyle = config.UsePathStyle
		// Several servers that are compatible with S3 refuse the checksums that the SDK
		// sends to AWS. The endpoint may also come from the environment.
		if options.BaseEndpoint != nil {
			options.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
			options.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		}
	})
	return &awsClient{
		s3Client: s3Client,
		bucket:   config.Bucket,
	}, nil
}

func (c *awsClient) GetObject(ctx context.Context, key string) ([]byte, error) {
	output, err := c.s3Client.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if hasErrorCode(err, "NoSuchKey") {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "reading %s: %w", c.describeKey(key), explainError(err))
	}
	if hasErrorCode(err, "AccessDenied") {
		return nil, fmt.Errorf("reading %s: %w. S3 also answers this if the object does not exist and the login is not allowed to list the bucket (s3:ListBucket)", c.describeKey(key), explainError(err))
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", c.describeKey(key), explainError(err))
	}
	defer output.Body.Close()

	object, err := io.ReadAll(output.Body)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", c.describeKey(key), err)
	}
	return object, nil
}

func (c *awsClient) PutObject(ctx context.Context, key string, object []byte) error {
	_, err := c.s3Client.PutObject(ctx, &awss3.PutObjectInput{
		Bucket:      aws.String(c.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(object),
		ContentType: aws.String("application/json"),
	})
	if err != nil {
		return fmt.Errorf("writing %s: %w", c.describeKey(key), explainError(err))
	}
	return nil
}

func (c *awsClient) CreateObject(ctx context.Context, key string, object []byte) error {
	_, err := c.s3Client.PutObject(ctx, &awss3.PutObjectInput{
		Bucket:      aws.String(c.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(object),
		ContentType: aws.String("application/json"),
		IfNoneMatch: aws.String("*"),
	})
	// 412 if the object exists, and 409 if another client is writing it.
	statusCode := getStatusCode(err)
	if statusCode == http.StatusPreconditionFailed || statusCode == http.StatusConflict {
		return errdefs.Errorf(errdefs.ErrAlreadyExists, "creating %s: %w", c.describeKey(key), explainError(err))
	}
	if err != nil {
		return fmt.Errorf("creating %s: %w", c.describeKey(key), explainError(err))
	}
	return nil
}

func (c *awsClient) DeleteObject(ctx context.Context, key string) error {
	_, err := c.s3Client.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil && !hasErrorCode(err, "NoSuchKey") {
		return fmt.Errorf("deleting %s: %w", c.describeKey(key), explainError(err))
	}
	return nil
}

func (c *awsClient) ListKeys(ctx context.Context, prefix string) ([]string, error) {
	var keys []string
	pages := awss3.NewListObjectsV2Paginator(c.s3Client, &awss3.ListObjectsV2Input{
		Bucket: aws.String(c.bucket),
		Prefix: aws.String(prefix),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, explainError(err)
		}
		for _, object := range page.Contents {
			keys = append(keys, aws.ToString(object.Key))
		}
	}
	return keys, nil
}

func (c *awsClient) describeKey(key string) string {
	return "s3://" + c.bucket + "/" + key
}

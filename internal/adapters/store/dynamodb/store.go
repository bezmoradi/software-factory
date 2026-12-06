package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/credentials/endpointcreds"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	partAttr    = "pk"
	sortAttr    = "sk"
	valueAttr   = "d"
	versionAttr = "v"
	callFor     = 30 * time.Second
	checkFor    = 30 * time.Second
	roleFor     = 10 * time.Second
	localKey    = "local"
)

type Options struct {
	Region        string
	Endpoint      string
	RoleURI       string
	RoleTokenFile string
}

type Client struct {
	api *ddb.Client
}

type Store struct {
	api  *ddb.Client
	name string
}

var _ storage.Store = (*Store)(nil)

func NewClient(opts Options) (*Client, error) {
	var creds aws.CredentialsProvider
	switch {
	case opts.Endpoint != "":
		creds = credentials.NewStaticCredentialsProvider(localKey, localKey, "")
	case opts.RoleURI != "":
		creds = aws.NewCredentialsCache(endpointcreds.New(opts.RoleURI, func(o *endpointcreds.Options) {
			o.HTTPClient = roleClient()
			if opts.RoleTokenFile != "" {
				o.AuthorizationTokenProvider = tokenFile(opts.RoleTokenFile)
			}
		}))
	default:
		return nil, errors.New("DynamoDB needs the task role's credentials endpoint, or an endpoint of its own for DynamoDB Local")
	}
	cfg := aws.Config{Region: opts.Region, Credentials: creds, HTTPClient: httpClient()}
	api := ddb.NewFromConfig(cfg, func(o *ddb.Options) {
		if opts.Endpoint != "" {
			o.BaseEndpoint = aws.String(opts.Endpoint)
		}
	})
	return &Client{api: api}, nil
}

type tokenFile string

func (f tokenFile) GetToken() (string, error) {
	data, err := os.ReadFile(string(f))
	if err != nil {
		return "", fmt.Errorf("the task role's token file can't be read: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

func (c *Client) Open(ctx context.Context, table string) (*Store, error) {
	ctx, cancel := context.WithTimeout(ctx, checkFor)
	defer cancel()
	out, err := c.api.DescribeTable(ctx, &ddb.DescribeTableInput{TableName: aws.String(table)})
	if _, ok := errors.AsType[*types.ResourceNotFoundException](err); ok {
		return nil, fmt.Errorf("the DynamoDB table %s doesn't exist, or the engine's AWS credentials can't see it", table)
	}
	if err != nil {
		return nil, fmt.Errorf("the DynamoDB table %s can't be described: %w", table, err)
	}
	if err := checkTable(table, out.Table); err != nil {
		return nil, err
	}
	return &Store{api: c.api, name: table}, nil
}

func checkTable(table string, d *types.TableDescription) error {
	if d == nil {
		return fmt.Errorf("DynamoDB described no table %s", table)
	}
	if d.TableStatus != types.TableStatusActive && d.TableStatus != types.TableStatusUpdating {
		return fmt.Errorf("the DynamoDB table %s is %s, and the engine needs it ACTIVE", table, d.TableStatus)
	}
	want := fmt.Errorf("the DynamoDB table %s must have the partition key %s and the sort key %s, both strings, and nothing else in its key", table, partAttr, sortAttr)
	if len(d.KeySchema) != 2 {
		return want
	}
	roles := map[string]types.KeyType{}
	for _, k := range d.KeySchema {
		roles[aws.ToString(k.AttributeName)] = k.KeyType
	}
	if roles[partAttr] != types.KeyTypeHash || roles[sortAttr] != types.KeyTypeRange {
		return want
	}
	kinds := map[string]types.ScalarAttributeType{}
	for _, a := range d.AttributeDefinitions {
		kinds[aws.ToString(a.AttributeName)] = a.AttributeType
	}
	if kinds[partAttr] != types.ScalarAttributeTypeS || kinds[sortAttr] != types.ScalarAttributeTypeS {
		return want
	}
	return nil
}

func roleClient() *http.Client {
	direct := awshttp.NewBuildableClient().GetTransport()
	direct.Proxy = nil
	return &http.Client{Transport: direct, Timeout: roleFor}
}

func httpClient() *http.Client {
	base := awshttp.NewBuildableClient().GetTransport()
	return &http.Client{Transport: traced(base), Timeout: callFor}
}

func traced(rt http.RoundTripper) http.RoundTripper {
	return otelhttp.NewTransport(labeled{base: rt, peer: attribute.String("sf.peer", "dynamodb")},
		otelhttp.WithFilter(func(r *http.Request) bool { return trace.SpanContextFromContext(r.Context()).IsValid() }),
	)
}

type labeled struct {
	base http.RoundTripper
	peer attribute.KeyValue
}

func (l labeled) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.base.RoundTrip(r)
	if lab, ok := otelhttp.ClientLabelerFromContext(r.Context()); ok {
		lab.Add(l.peer)
		if err == nil {
			lab.Add(attribute.String("sf.http.status_class", strconv.Itoa(resp.StatusCode/100)+"xx"))
		}
	}
	return resp, err
}

func keyOf(k storage.Key) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		partAttr: &types.AttributeValueMemberS{Value: k.Part},
		sortAttr: &types.AttributeValueMemberS{Value: k.Sort},
	}
}

func number(n int64) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(n, 10)}
}

func versionOf(attrs map[string]types.AttributeValue) (int64, error) {
	n, ok := attrs[versionAttr].(*types.AttributeValueMemberN)
	if !ok {
		return 0, errors.New("a row without a version")
	}
	v, err := strconv.ParseInt(n.Value, 10, 64)
	if err != nil || v < 1 {
		return 0, fmt.Errorf("a row whose version %q isn't a number from 1", n.Value)
	}
	return v, nil
}

func decode(attrs map[string]types.AttributeValue) (storage.Item, error) {
	part, okPart := attrs[partAttr].(*types.AttributeValueMemberS)
	sort, okSort := attrs[sortAttr].(*types.AttributeValueMemberS)
	if !okPart || !okSort {
		return storage.Item{}, errors.New("a row without its key")
	}
	version, err := versionOf(attrs)
	if err != nil {
		return storage.Item{}, err
	}
	item := storage.Item{Key: storage.Key{Part: part.Value, Sort: sort.Value}, Version: version, Value: []byte{}}
	switch d := attrs[valueAttr].(type) {
	case nil:
	case *types.AttributeValueMemberB:
		if d.Value != nil {
			item.Value = d.Value
		}
	default:
		return storage.Item{}, errors.New("a row whose value isn't binary")
	}
	return item, nil
}

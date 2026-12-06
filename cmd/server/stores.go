package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bezmoradi/software-factory/internal/adapters/git/state"
	"github.com/bezmoradi/software-factory/internal/adapters/store/dynamodb"
	"github.com/bezmoradi/software-factory/internal/adapters/store/sqlite"
	"github.com/bezmoradi/software-factory/internal/core/shared"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	recordsFile         = "engine.db"
	secretsFile         = "secrets.db"
	recordsTableSetting = "SF_DYNAMODB_TABLE"
	secretsTableSetting = "SF_DYNAMODB_SECRETS_TABLE"
	endpointSetting     = "SF_DYNAMODB_ENDPOINT"
)

var tableName = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,255}$`)

const (
	ecsRoleHost      = "169.254.170.2"
	relativeRoleURI  = "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI"
	fullRoleURI      = "AWS_CONTAINER_CREDENTIALS_FULL_URI"
	roleTokenSetting = "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"
)

var roleHosts = []string{"localhost", ecsRoleHost, "169.254.170.23", "fd00:ec2::23"}

type cloudTables struct {
	records  string
	secrets  string
	endpoint string
	dynamodb dynamodb.Options
}

func parseCloudTables(getenv func(string) string) (cloudTables, bool, error) {
	t := cloudTables{records: getenv(recordsTableSetting), secrets: getenv(secretsTableSetting), endpoint: getenv(endpointSetting)}
	switch {
	case t.records == "" && t.secrets == "" && t.endpoint == "":
		return t, false, nil
	case t.records == "" && t.secrets == "":
		return t, false, fmt.Errorf("%s is set without %s and %s; set both tables to keep the engine's records in DynamoDB, or unset it", endpointSetting, recordsTableSetting, secretsTableSetting)
	case t.records == "" || t.secrets == "":
		return t, false, fmt.Errorf("%s and %s go together: set both to keep the engine's records in DynamoDB, or neither to keep them in the state folder", recordsTableSetting, secretsTableSetting)
	}
	for _, x := range []struct{ name, value string }{{recordsTableSetting, t.records}, {secretsTableSetting, t.secrets}} {
		if !tableName.MatchString(x.value) {
			return t, false, fmt.Errorf("%s must be a DynamoDB table name, 3 to 255 letters, digits, _, - or .; got %q", x.name, x.value)
		}
	}
	if t.records == t.secrets {
		return t, false, fmt.Errorf("%s and %s must name two different tables, so git host tokens and credentials stay apart from the records", recordsTableSetting, secretsTableSetting)
	}
	if t.endpoint != "" && !endpointURL(t.endpoint) {
		return t, false, fmt.Errorf("%s must be an http or https URL with a host and nothing after it but an optional port, such as http://127.0.0.1:8000; got %q", endpointSetting, t.endpoint)
	}
	t.dynamodb = dynamodb.Options{Region: cmp.Or(getenv("AWS_REGION"), getenv("AWS_DEFAULT_REGION")), Endpoint: t.endpoint}
	if t.dynamodb.Region == "" {
		return t, false, errors.New("DynamoDB needs a region: set AWS_REGION")
	}
	if t.endpoint != "" {
		return t, true, nil
	}
	role, err := roleCredentials(getenv)
	if err != nil {
		return t, false, err
	}
	t.dynamodb.RoleURI, t.dynamodb.RoleTokenFile = role, getenv(roleTokenSetting)
	if t.dynamodb.RoleTokenFile != "" && !filepath.IsAbs(t.dynamodb.RoleTokenFile) {
		return t, false, fmt.Errorf("%s must be an absolute path; got %q", roleTokenSetting, t.dynamodb.RoleTokenFile)
	}
	return t, true, nil
}

func roleCredentials(getenv func(string) string) (string, error) {
	if rel := getenv(relativeRoleURI); rel != "" {
		if !strings.HasPrefix(rel, "/") {
			return "", fmt.Errorf("%s must be a path starting with /; got %q", relativeRoleURI, rel)
		}
		return "http://" + ecsRoleHost + rel, nil
	}
	full := getenv(fullRoleURI)
	if full == "" {
		return "", fmt.Errorf("the engine reads DynamoDB only with its task role's credentials, and neither %s nor %s is set: give the engine's task a task role, which sets the first, or set %s for DynamoDB Local; the engine never reads AWS key variables or profiles", relativeRoleURI, fullRoleURI, endpointSetting)
	}
	u, err := url.Parse(full)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && (u.Scheme != "http" || !roleHost(u.Hostname())) {
		return "", fmt.Errorf("%s must be an https URL, or an http URL on a loopback address or the container credentials address; got %q", fullRoleURI, full)
	}
	return full, nil
}

func roleHost(host string) bool {
	if slices.Contains(roleHosts, host) {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

func endpointURL(v string) bool {
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil &&
		(u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery
}

type stores struct {
	records storage.Store
	secrets storage.Store
	closers []func() error
}

func openStores(ctx context.Context, dir string, tables cloudTables, cloud bool, logger shared.Logger) (stores, error) {
	if cloud {
		return openCloudStores(ctx, tables, logger)
	}
	records, err := sqlite.Open(ctx, filepath.Join(dir, recordsFile), sqlite.Options{})
	if err != nil {
		return stores{}, fmt.Errorf("state folder: records: %w", err)
	}
	secrets, err := sqlite.Open(ctx, filepath.Join(dir, secretsFile), sqlite.Options{SecureDelete: true})
	if err != nil {
		_ = records.Close()
		return stores{}, fmt.Errorf("state folder: secrets: %w", err)
	}
	return stores{records: records, secrets: secrets, closers: []func() error{records.Close, secrets.Close}}, nil
}

func openCloudStores(ctx context.Context, tables cloudTables, logger shared.Logger) (stores, error) {
	if tables.endpoint != "" {
		logger.Warn("records store", "event", "endpoint-set", "variable", endpointSetting, "endpoint", tables.endpoint, "why", "the engine's records go to this DynamoDB endpoint instead of AWS's own, which is for DynamoDB Local in development")
	}
	client, err := dynamodb.NewClient(tables.dynamodb)
	if err != nil {
		return stores{}, fmt.Errorf("records store: %w", err)
	}
	records, err := client.Open(ctx, tables.records)
	if err != nil {
		return stores{}, fmt.Errorf("records store: %s: %w", recordsTableSetting, err)
	}
	secrets, err := client.Open(ctx, tables.secrets)
	if err != nil {
		return stores{}, fmt.Errorf("records store: %s: %w", secretsTableSetting, err)
	}
	logger.Info("records store", "event", "dynamodb", "records", tables.records, "secrets", tables.secrets)
	return stores{records: records, secrets: secrets}, nil
}

func (s stores) base(dir string) (state.Base, error) {
	return state.NewBase(dir, s.records, s.secrets)
}

func openScratch(path string) (state.Scratch, error) {
	return sqlite.Open(context.Background(), path, sqlite.Options{})
}

func (s stores) close() error {
	var errs []error
	for _, c := range s.closers {
		errs = append(errs, c())
	}
	return errors.Join(errs...)
}

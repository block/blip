// Copyright 2024 Block, Inc.

// Package dbconn provides a Factory that makes *sql.DB connections to MySQL.
package dbconn

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/block/blip/v2"
	"github.com/block/blip/v2/aws"
	"github.com/block/blip/v2/credentials"
)

// rdsAddr matches Amazon RDS hostnames with optional :port suffix.
// It's used to automatically load the Amazon RDS CA and enable TLS,
// unless config.aws.disable-auto-tls is true.
var rdsAddr = regexp.MustCompile(`rds\.amazonaws\.com(:\d+)?$`)

// portSuffix matches optional :port suffix on addresses. It's used to
// strip the port suffix before passing the hostname to LoadTLS.
var portSuffix = regexp.MustCompile(`:\d+$`)

// DefaultCredentialTimeout bounds how long Make waits for the first
// credentials. It's long because the first call to an AWS source (Secrets
// Manager or IAM auth) might have to fetch AWS credentials, for example EKS
// IRSA AssumeRoleWithWebIdentity plus a cross-account AssumeRole, which can
// take several seconds. Use WithCredentialTimeout to change it.
const DefaultCredentialTimeout = 30 * time.Second

// factory is the internal implementation of blip.DbFactory.
type factory struct {
	awsConfig            blip.AWSConfigFactory
	modifyDB             func(*sql.DB, string)
	passwordSecretParser blip.PasswordSecretParser

	// credentialTimeout is set by WithCredentialTimeout. Zero means
	// DefaultCredentialTimeout, so the zero value factory has the default.
	// Negative means no timeout.
	credentialTimeout time.Duration
}

// ConnFactoryOption configures the default MySQL connection factory.
type ConnFactoryOption func(*factory)

// WithPasswordSecretParser sets the parser used for AWS Secrets Manager
// password-secret payloads.
func WithPasswordSecretParser(parser blip.PasswordSecretParser) ConnFactoryOption {
	return func(f *factory) {
		f.passwordSecretParser = parser
	}
}

// WithCredentialTimeout sets how long Make waits for the credentials reload
// func to return the first credentials. The default is DefaultCredentialTimeout.
// Zero disables the timeout, so a hung credentials source blocks Make, and
// therefore a monitor stop or Blip startup, until it returns. It panics if d is
// negative, so validate a value from user config before passing it. It does
// not affect credential reloads by the mysql-hotswap-dsn driver, which use the
// connect context.
func WithCredentialTimeout(d time.Duration) ConnFactoryOption {
	if d < 0 {
		panic(fmt.Sprintf("dbconn.WithCredentialTimeout: negative timeout %s", d))
	}
	if d == 0 {
		d = -1 // no timeout; see factory.credentialTimeout
	}
	return func(f *factory) {
		f.credentialTimeout = d
	}
}

// NewConnFactory returns a blip.NewConnFactory that connects to MySQL.
// This is the only blip.NewConnFactor. It is created in Server.Defaults.
func NewConnFactory(awsConfig blip.AWSConfigFactory, modifyDB func(*sql.DB, string), opts ...ConnFactoryOption) factory {
	f := factory{
		awsConfig: awsConfig,
		modifyDB:  modifyDB,
	}
	for _, opt := range opts {
		opt(&f)
	}
	return f
}

// Make makes a *sql.DB for the given monitor config. On success, it also returns
// a print-safe DSN (with any password replaced by "..."). The config must be
// copmlete: defaults, env var, and monitor var interpolations already applied,
// which is done by the monitor.Loader in its private merge method.
func (f factory) Make(cfg blip.ConfigMonitor) (*sql.DB, string, error) {
	// ----------------------------------------------------------------------
	// my.cnf

	// Make a copy of the config before modifying it so that it can be used later,
	// specifically for reloading TLS where we need to determine where the updates
	// should come from
	originalCfg := cfg

	// Set values in cfg blip.ConfigMonitor from values in my.cnf. This does
	// not overwrite any values in cfg already set. For exmaple, if username
	// is specified in both, the default my.cnf username is ignored and the
	// explicit cfg.Username is kept/used.
	if cfg.MyCnf != "" {
		blip.Debug("%s reads mycnf %s", cfg.MonitorId, cfg.MyCnf)
		def, tls, err := ParseMyCnf(cfg.MyCnf)
		if err != nil {
			return nil, "", err
		}
		cfg.ApplyDefaults(blip.Config{MySQL: def, TLS: tls})
	}

	// ----------------------------------------------------------------------
	// Connect timeout

	// Bound how long the driver waits to dial MySQL (DSN param "timeout").
	// Without it, the driver dials with no timeout, so an unreachable host
	// (e.g. one that drops packets) blocks each new connection for as long
	// as the kernel retries the TCP SYN, which is minutes on Linux.
	timeout, err := connectTimeout(cfg.TimeoutConnect)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", cfg.MonitorId, err)
	}

	// ----------------------------------------------------------------------
	// TCP or Unix socket

	net := ""
	addr := ""
	if cfg.Socket != "" {
		net = "unix"
		addr = cfg.Socket
	} else {
		net = "tcp"
		addr = cfg.Hostname
	}

	// ----------------------------------------------------------------------
	// Pasword reload func

	// Blip presumes that credentials are rotated for security. So we create
	// a callback that relaods the credentials based on its method: static, file,
	// Amazon IAM auth token, etc. The special mysql-hotswap-dsn driver (below)
	// calls this func when MySQL returns an authentication error.
	credentialFunc, err := f.Credentials(cfg)
	if err != nil {
		return nil, "", err
	}

	// Test the credentials reload func, i.e. get the current credentials, which
	// might just be a static credentials in the Blip config file or another file,
	// but it could be something dynamic like an Amazon IAM auth token.
	ctx, cancel := f.credentialContext()
	defer cancel()
	credentials, err := credentialFunc(ctx)
	if err != nil {
		return nil, "", err
	}

	// Credentials are username:password--part of the DSN created below
	cred := credentials.Username
	if credentials.Password != "" {
		cred += ":" + credentials.Password
	}

	// ----------------------------------------------------------------------
	// Load TLS

	params := []string{"parseTime=true", "interpolateParams=true"}
	if timeout > 0 {
		params = append(params, "timeout="+timeout.String())
	}

	// Go says "either ServerName or InsecureSkipVerify must be specified".
	// This is a pathological case: socket and TLS but no hostname to verify
	// and user didn't explicitly set skip-verify=true. So we set this latter
	// automatically because Go will certainly error if we don't.
	if net == "unix" && cfg.TLS.Set() && cfg.Hostname == "" && !blip.True(cfg.TLS.SkipVerify) {
		b := true
		cfg.TLS.SkipVerify = &b
		blip.Debug("%s: auto-enabled skip-verify on socket with TLS but no hostname", cfg.MonitorId)
	}

	// Load and register TLS, if any
	tlsConfig, err := cfg.TLS.LoadTLS(portSuffix.ReplaceAllString(cfg.Hostname, ""))
	if err != nil {
		return nil, "", err
	}

	if tlsConfig != nil {
		if err := mysql.RegisterTLSConfig(cfg.MonitorId, tlsConfig); err != nil {
			return nil, "", fmt.Errorf("cannot register TLS config: %w", err)
		}
		params = append(params, "tls="+cfg.MonitorId)
		blip.Debug("%s: TLS enabled", cfg.MonitorId)

		// TLS is configured, so make sure we reload it when the credentials are reloaded in case
		// it was changed
		origCredentialFunc := credentialFunc
		credentialFunc = func(ctx context.Context) (blip.DbCredentials, error) {
			creds, err := origCredentialFunc(ctx)
			if err != nil {
				return creds, err
			}

			// Get a copy of the original configuration and apply the
			// TLS configuration to it as a default value. If blipConfig
			// already has TLS settings in place then creds.TLS is ignored
			blipConfig := originalCfg
			blipConfig.ApplyDefaults(blip.Config{TLS: creds.TLS})

			// Determine if we need to set SkipVerify
			if blipConfig.Socket != "" && blipConfig.TLS.Set() && blipConfig.Hostname == "" && !blip.True(blipConfig.TLS.SkipVerify) {
				b := true
				blipConfig.TLS.SkipVerify = &b
				blip.Debug("%s: auto-enabled skip-verify on socket with TLS but no hostname", blipConfig.MonitorId)
			}

			tlsConfig, err := blipConfig.TLS.LoadTLS(portSuffix.ReplaceAllString(blipConfig.Hostname, ""))
			if err != nil {
				// Don't interrupt the password reload if we have an error loading TLS.
				// If there was a change we will get an error when trying to re-connect
				// so log the error and continue
				slog.Error("cannot reload TLS settings", "monitor-id", blipConfig.MonitorId, "error", err)

				return creds, nil
			}

			// Register then TLS config, if we have any. If the user previously specified TLS settings
			// then they should still exist now. If they don't we will leave the old settings in place,
			// which may generate an error when Blip tries to reconnect.
			if tlsConfig != nil {
				if err := mysql.RegisterTLSConfig(blipConfig.MonitorId, tlsConfig); err != nil {
					slog.Error("cannot reload TLS settings", "monitor-id", blipConfig.MonitorId, "error", err)
					return creds, nil
				}
				blip.Debug("%s: Re-registring TLS", blipConfig.MonitorId)
			}

			return creds, nil
		}
	}

	// Use built-in Amazon RDS CA if password is AWS IAM auth or Secrets Manager
	// and auto-TLS is still enabled (default) and user didn't provide an explicit
	// TLS config (above). This latter is really forward-looking: Amazon rotates
	// its certs, so eventually the Blip built-in will be out of date. But user
	// will never be blocked (waiting for a new Blip release) because they can
	// override the built-in Amazon cert.
	if (blip.True(cfg.AWS.IAMAuth) || cfg.AWS.PasswordSecret != "") &&
		!blip.True(cfg.AWS.DisableAutoTLS) &&
		tlsConfig == nil {

		blip.Debug("%s: auto AWS TLS: using IAM auth or Secrets Manager", cfg.MonitorId)
		aws.RegisterRDSCA() // safe to call multiple times
		params = append(params, "tls=rds")
	}

	if rdsAddr.MatchString(addr) && !blip.True(cfg.AWS.DisableAutoTLS) && tlsConfig == nil {
		blip.Debug("%s: auto AWS TLS: hostname has suffix .rds.amazonaws.com", cfg.MonitorId)
		aws.RegisterRDSCA() // safe to call multiple times
		params = append(params, "tls=rds")
	}

	// ----------------------------------------------------------------------
	// IAM auto requires cleartext passwords (the auth token is already encryopted)

	if blip.True(cfg.AWS.IAMAuth) {
		params = append(params, "allowCleartextPasswords=true")
	}

	// ----------------------------------------------------------------------
	// Create DSN and *sql.DB

	dsn := fmt.Sprintf("%s@%s(%s)/", cred, net, addr)
	if len(params) > 0 {
		dsn += "?" + strings.Join(params, "&")
	}

	// mysql-hotswap-dsn is a special driver; see reload_password.go.
	// Remember: this does NOT connect to MySQL; it only creates a valid
	// *sql.DB connection pool. Since the caller is Monitor.Run (indirectly
	// via the blip.DbFactory it was given), actually connecting to MySQL
	// happens (probably) by monitor/Engine.Prepare, or possibly by other
	// components (plan loader, LPA, heartbeat, etc.)
	db, err := sql.Open("mysql-hotswap-dsn", dsn)
	if err != nil {
		return nil, "", err
	}

	// ======================================================================
	// Valid db/DSN, do not return error past here
	// ======================================================================

	// Now that we know the DSN/DB are valid, register the credential reload func.
	// Don't do this earlier becuase there's no way to unregister it, which is
	// probably a bug/leak if/when Blip allows dyanmically unloading monitors.
	_ = Repo.Add(addr, credentialFunc) // always returns nil

	// Limit Blip to 3 MySQL conn by default: 1 or 2 for metrics, and 1 for
	// LPA, heartbeat, etc. Since all metrics are supposed to collect in a
	// matter of milliseconds, 3 should be more than enough.
	db.SetMaxOpenConns(3)
	db.SetMaxIdleConns(3)

	// Let user-provided plugin set/change DB
	if f.modifyDB != nil {
		f.modifyDB(db, dsn)
	}

	return db, RedactedDSN(dsn), nil
}

// credentialContext returns the context for the first call to the credentials
// reload func in Make. It has a deadline unless WithCredentialTimeout(0)
// disabled it.
func (f factory) credentialContext() (context.Context, context.CancelFunc) {
	switch {
	case f.credentialTimeout < 0:
		return context.WithCancel(context.Background())
	case f.credentialTimeout == 0:
		return context.WithTimeout(context.Background(), DefaultCredentialTimeout)
	default:
		return context.WithTimeout(context.Background(), f.credentialTimeout)
	}
}

// Credentials creates a credentials reload function (callback) based on the
// configured credential method. This function is used by the mysql-hotswap-dsn
// driver (see reload_password.go). For a consistent abstraction, all
// credentials are fetched via a reload func, even a static credential specified
// in the Blip config file.
func (f factory) Credentials(cfg blip.ConfigMonitor) (CredentialFunc, error) {
	credentialFunc, selected, err := credentials.NewFactory(f.awsConfig, f.passwordSecretParser).Dynamic(cfg, "3306")
	if err != nil || selected {
		return credentialFunc, err
	}

	// Credentials in my.cnf file, could be rotated (username and/or password, along with TLS config)
	if cfg.MyCnf != "" {
		blip.Debug("%s my.cnf credentials", cfg.MonitorId)
		return func(context.Context) (blip.DbCredentials, error) {
			cfg, tlscfg, err := ParseMyCnf(cfg.MyCnf)
			if err != nil {
				return blip.DbCredentials{}, err
			}
			return blip.DbCredentials{
				Password: cfg.Password,
				Username: cfg.Username,
				TLS:      tlscfg,
			}, err
		}, nil
	}

	return credentials.Static(cfg), nil
}

// --------------------------------------------------------------------------

const (
	default_mysql_socket  = "/tmp/mysql.sock"
	default_distro_socket = "/var/lib/mysql/mysql.sock"
)

func Sockets() []string {
	sockets := []string{}
	seen := map[string]bool{}
	for socket := range strings.SplitSeq(socketList(), "\n") {
		socket = strings.TrimSpace(socket)
		if socket == "" {
			continue
		}
		if seen[socket] {
			continue
		}
		seen[socket] = true
		if !isSocket(socket) {
			continue
		}
		sockets = append(sockets, socket)
	}

	if len(sockets) == 0 {
		blip.Debug("no sockets, using defaults")
		if isSocket(default_mysql_socket) {
			sockets = append(sockets, default_mysql_socket)
		}
		if isSocket(default_distro_socket) {
			sockets = append(sockets, default_distro_socket)
		}
	}

	blip.Debug("sockets: %v", sockets)
	return sockets
}

func socketList() string {
	cmd := exec.CommandContext(context.Background(), "sh", "-c", "netstat -f unix | grep mysql | grep -v mysqlx | awk '{print $NF}'")
	output, err := cmd.Output()
	if err != nil {
		blip.Debug("%s", err)
	}
	return string(output)
}

func isSocket(file string) bool {
	fi, err := os.Stat(file)
	if err != nil {
		return false
	}
	return fi.Mode()&fs.ModeSocket != 0
}

func RedactedDSN(dsn string) string {
	redactedPassword, err := mysql.ParseDSN(dsn)
	if err != nil { // ok to ignore
		blip.Debug("mysql.ParseDSN error: %s", err)
	}
	redactedPassword.Passwd = "..."
	return redactedPassword.FormatDSN()

}

// connectTimeout parses config.monitor.timeout-connect into the MySQL driver
// dial timeout. An empty value returns the default (DEFAULT_MONITOR_TIMEOUT_CONNECT)
// because callers can pass a monitor config without defaults applied. A zero
// value ("0" or "0s") explicitly disables the timeout, which is the driver
// default: the dial waits on the operating system's TCP connect timeout.
func connectTimeout(s string) (time.Duration, error) {
	if s == "" {
		s = blip.DEFAULT_MONITOR_TIMEOUT_CONNECT
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid timeout-connect %q: %w", s, err)
	}
	if d < 0 {
		return 0, fmt.Errorf("invalid timeout-connect %q: must be zero or greater", s)
	}
	return d, nil
}

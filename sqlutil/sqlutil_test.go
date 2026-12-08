// Copyright 2024 Block, Inc.

package sqlutil

import (
	"context"
	"testing"

	"github.com/cashapp/blip/v2/test"
)

func TestFloat64(t *testing.T) {
	type test struct {
		s  string
		f  float64
		ok bool
	}
	floatTests := []test{
		{s: "0.0", f: 0, ok: true},
		{s: "1.0", f: 1.0, ok: true},
		{s: "1", f: 1.0, ok: true},
	}
	for _, ft := range floatTests {
		f, ok := Float64(ft.s)
		if f != ft.f {
			t.Errorf("Float64(\"%s\"): got %f, expected 1.0", ft.s, ft.f)
		}
		if ok != ft.ok {
			t.Errorf("Float64(\"%s\"): conversion ok=%t, expected ok=%t", ft.s, ok, ft.ok)
		}
	}
}

func TestInList(t *testing.T) {
	values := []string{"bleh;", "`something`"}
	result := INList(values, "'")
	expected := "'bleh','something'"

	if expected != result {
		t.Errorf("INList(%v, \"'\"): got %s, expected %s", values, result, expected)
	}
}

func TestParseMySQLVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		major   int
		minor   int
		patch   int
		wantErr bool
	}{
		{name: "mysql 8.4.13", version: "8.4.13", major: 8, minor: 4, patch: 13},
		{name: "surrounding whitespace", version: " 8.4.13 \n", major: 8, minor: 4, patch: 13},
		{name: "four-part version", version: "8.4.7.1", major: 8, minor: 4, patch: 7},
		{name: "mysql 9.1.0", version: "9.1.0", major: 9, minor: 1, patch: 0},
		{name: "mysql 26.7.0", version: "26.7.0", major: 26, minor: 7, patch: 0},
		{name: "prerelease suffix", version: "8.0.22-log", major: 8, minor: 0, patch: 22},
		{name: "percona suffix", version: "8.0.35-27", major: 8, minor: 0, patch: 35},
		{name: "ubuntu suffix", version: "8.0.35-0ubuntu0.22.04.1", major: 8, minor: 0, patch: 35},
		{name: "debian mariadb suffix", version: "10.11.6-MariaDB-1:10.11.6+maria~ubu2204", major: 10, minor: 11, patch: 6},
		{name: "mysql 5.7", version: "5.7.44-log", major: 5, minor: 7, patch: 44},
		{name: "rds engine string", version: "8.0.mysql_aurora.3.04.0", major: -1, minor: -1, patch: -1, wantErr: true},
		{name: "suffix only", version: "-log", major: -1, minor: -1, patch: -1, wantErr: true},
		{name: "garbage string", version: "not-a-version", major: -1, minor: -1, patch: -1, wantErr: true},
		{name: "whitespace only", version: "   ", major: -1, minor: -1, patch: -1, wantErr: true},
		{name: "empty string", version: "", major: -1, minor: -1, patch: -1, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			major, minor, patch, err := parseMySQLVersion(tc.version)
			if (err != nil) != tc.wantErr {
				t.Fatalf("parseMySQLVersion(%q) err = %v, wantErr = %t", tc.version, err, tc.wantErr)
			}
			if major != tc.major || minor != tc.minor || patch != tc.patch {
				t.Fatalf("parseMySQLVersion(%q) = (%d, %d, %d), expected (%d, %d, %d)",
					tc.version, major, minor, patch, tc.major, tc.minor, tc.patch)
			}
		})
	}
}

func TestMySQLVersionGTE(t *testing.T) {
	tests := []struct {
		name    string
		current string
		target  string
		want    bool
		wantErr bool
	}{
		{name: "8.4.13 >= 8.0.22", current: "8.4.13", target: "8.0.22", want: true},
		{name: "8.4.7.1 >= 8.0.22", current: "8.4.7.1", target: "8.0.22", want: true},
		{name: "9.1.0 >= 8.0.22", current: "9.1.0", target: "8.0.22", want: true},
		{name: "8.0.22-log >= 8.0.22", current: "8.0.22-log", target: "8.0.22", want: true},
		{name: "8.0.14-log >= 8.0.14", current: "8.0.14-log", target: "8.0.14", want: true},
		{name: "8.0.21-log < 8.0.22", current: "8.0.21-log", target: "8.0.22", want: false},
		{name: "percona 8.0.35-27 >= 8.0.22", current: "8.0.35-27", target: "8.0.22", want: true},
		{name: "debian mariadb 10.11.6 >= 8.0.14", current: "10.11.6-MariaDB-1:10.11.6+maria~ubu2204", target: "8.0.14", want: true},
		{name: "whitespace 8.4.13 >= 8.0.22", current: " 8.4.13 \n", target: "8.0.22", want: true},
		{name: "5.7.44-log < 8.0.22", current: "5.7.44-log", target: "8.0.22", want: false},
		{name: "invalid current", current: "8.0.mysql_aurora.3.04.0", target: "8.0.22", want: false, wantErr: true},
		{name: "garbage current", current: "not-a-version", target: "8.0.22", want: false, wantErr: true},
		{name: "invalid target", current: "8.4.13", target: "not-a-version", want: false, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := mysqlVersionGTE(tc.current, tc.target)
			if (err != nil) != tc.wantErr {
				t.Fatalf("mysqlVersionGTE(%q, %q) err = %v, wantErr = %t", tc.current, tc.target, err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("mysqlVersionGTE(%q, %q) = %t, expected %t", tc.current, tc.target, got, tc.want)
			}
		})
	}
}

func TestMySQLVersionMySQL80And84(t *testing.T) {
	tests := []struct {
		distro string
		major  int
		minor  int
	}{
		{distro: "mysql80", major: 8, minor: 0},
		{distro: "mysql84", major: 8, minor: 4},
	}

	for _, tc := range tests {
		t.Run(tc.distro, func(t *testing.T) {
			_, db, err := test.Connection(tc.distro)
			if err != nil {
				if test.Build {
					t.Skipf("%s not running", tc.distro)
				}
				t.Fatal(err)
			}
			defer db.Close()

			ctx := context.Background()
			major, minor, patch := MySQLVersion(ctx, db)
			if major != tc.major || minor != tc.minor || patch < 0 {
				t.Fatalf("MySQLVersion() = (%d, %d, %d), expected (%d, %d, >=0)",
					major, minor, patch, tc.major, tc.minor)
			}

			for _, target := range []string{"8.0.14", "8.0.22"} {
				ok, err := MySQLVersionGTE(target, db, ctx)
				if err != nil {
					t.Fatalf("MySQLVersionGTE(%q) err = %v", target, err)
				}
				if !ok {
					t.Fatalf("MySQLVersionGTE(%q) = false on %s, expected true", target, tc.distro)
				}
			}
		})
	}
}

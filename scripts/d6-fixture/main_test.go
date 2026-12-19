package main

import "testing"

func TestFixtureTargetGuard(t *testing.T) {
	for _, tc := range []struct {
		name, dsn string
		ok        bool
	}{
		{"dedicated", "root@tcp(127.0.0.1:13326)/slg_test_0123456789abcdef", true},
		{"home", "root@tcp(127.0.0.1:3308)/my_clan_wars", false},
		{"remote", "root@tcp(172.20.176.1:13326)/slg_test_0123456789abcdef", false},
		{"existing", "root@tcp(127.0.0.1:13326)/my_clan_wars", false},
		{"missing", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SLG_D6_ADMIN_DSN", tc.dsn)
			if (validateTarget() == nil) != tc.ok {
				t.Fatal("target guard")
			}
			if !tc.ok {
				if run() == nil {
					t.Fatal("unsafe seed accepted")
				}
			}
		})
	}
}

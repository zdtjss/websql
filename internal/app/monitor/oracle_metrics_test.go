package monitor

import (
	"errors"
	"strings"
	"testing"
)

func TestOracleMetricErrReason(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want []string
	}{
		{
			name: "ORA-00942 视为缺少视图权限",
			err:  errors.New("ORA-00942: table or view does not exist"),
			want: []string{"缺少 v$sysstat 查询权限", "ORA-00942"},
		},
		{
			name: "ORA-01031 权限不足",
			err:  errors.New("ORA-01031: insufficient privileges"),
			want: []string{"缺少 v$sysstat 查询权限"},
		},
		{
			name: "其他 Oracle 错误带错误码",
			err:  errors.New("ORA-01013: user requested cancel of current operation"),
			want: []string{"查询 v$sysstat 失败", "ORA-01013"},
		},
		{
			name: "未知错误不暴露驱动原文",
			err:  errors.New("connection reset by peer"),
			want: []string{"查询 v$sysstat 失败"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := oracleMetricErrReason("v$sysstat", tc.err)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("oracleMetricErrReason() = %q, 缺少 %q", got, want)
				}
			}
		})
	}
}

func TestOracleViewErrMessage(t *testing.T) {
	got := oracleViewErrMessage("v$parameter", errors.New("ORA-00942: table or view does not exist"))
	for _, want := range []string{"v$parameter", "ORA-00942", "SELECT ANY DICTIONARY", "SELECT_CATALOG_ROLE"} {
		if !strings.Contains(got, want) {
			t.Errorf("oracleViewErrMessage() = %q, 缺少 %q", got, want)
		}
	}

	got = oracleViewErrMessage("v$sysstat", errors.New("ORA-12170: TNS:Connect timeout occurred"))
	if !strings.Contains(got, "ORA-12170") || strings.Contains(got, "SELECT ANY DICTIONARY") {
		t.Errorf("非权限错误不应给出授权提示: %q", got)
	}
}

func TestParseOracleStatInt(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"12345", 12345},
		{" 42 ", 42},
		{"1.23e+07", 12300000},
		{"3.9", 3},
		{"", 0},
		{"abc", 0},
	}
	for _, tc := range cases {
		if got := parseOracleStatInt(tc.in); got != tc.want {
			t.Errorf("parseOracleStatInt(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

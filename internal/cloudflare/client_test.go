package cloudflare

import (
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/cloudflare/cloudflare-go/v7/shared"
)

func TestMatchPermissionGroups(t *testing.T) {
	groups := []PermissionGroup{
		{ID: "id-read", Name: "Zone Read"},
		{ID: "id-purge", Name: "Cache Purge"},
		{ID: "id-dns", Name: "DNS Write", Meta: PermissionGroupMeta{Key: "com.cloudflare.api.dns.write"}},
	}

	tests := []struct {
		name    string
		inputs  []string
		wantIDs []string
		wantErr bool
	}{
		{name: "by id case-insensitive", inputs: []string{"ID-READ"}, wantIDs: []string{"id-read"}},
		{name: "by normalized name", inputs: []string{"zone_read", "cache-purge"}, wantIDs: []string{"id-read", "id-purge"}},
		{name: "by meta key", inputs: []string{"com.cloudflare.api.dns.write"}, wantIDs: []string{"id-dns"}},
		{name: "unknown input", inputs: []string{"Zone:Delete"}, wantErr: true},
		{name: "no inputs", inputs: nil, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, matched, err := matchPermissionGroups(groups, tt.inputs)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got none")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var paramIDs, groupIDs []string
			for _, p := range params {
				paramIDs = append(paramIDs, p.ID.Value)
			}
			for _, g := range matched {
				groupIDs = append(groupIDs, g.ID)
			}
			if !reflect.DeepEqual(paramIDs, tt.wantIDs) || !reflect.DeepEqual(groupIDs, tt.wantIDs) {
				t.Fatalf("got params %v, groups %v; want %v", paramIDs, groupIDs, tt.wantIDs)
			}
		})
	}
}

func TestBuildTokenParamsFromPolicies(t *testing.T) {
	expires := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("CET", 3600))
	zonePolicy := Policy{
		Resources:        map[string]interface{}{"com.cloudflare.api.account.zone.abc": "*"},
		PermissionGroups: []PolicyPermissionGroup{{ID: "id-read"}},
	}

	tests := []struct {
		name       string
		policies   []Policy
		expiresOn  *time.Time
		cidrs      []string
		wantErr    bool
		wantEffect shared.TokenPolicyEffect
	}{
		{name: "default effect is allow", policies: []Policy{zonePolicy}, wantEffect: shared.TokenPolicyEffectAllow},
		{name: "deny effect", policies: []Policy{{Effect: "deny", Resources: zonePolicy.Resources}}, wantEffect: shared.TokenPolicyEffectDeny},
		{name: "with expiry and cidrs", policies: []Policy{zonePolicy}, expiresOn: &expires, cidrs: []string{"10.0.0.1/32", "10.0.1.0/24"}, wantEffect: shared.TokenPolicyEffectAllow},
		{name: "invalid effect", policies: []Policy{{Effect: "maybe"}}, wantErr: true},
		{name: "no policies", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, err := buildTokenParamsFromPolicies("prefix-1", tt.policies, tt.expiresOn, tt.cidrs)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got none")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if params.Name.Value != "prefix-1" {
				t.Errorf("name = %q", params.Name.Value)
			}
			if got := params.Policies.Value[0].Effect.Value; got != tt.wantEffect {
				t.Errorf("effect = %q, want %q", got, tt.wantEffect)
			}
			if tt.expiresOn != nil && !params.ExpiresOn.Value.Equal(*tt.expiresOn) {
				t.Errorf("expires = %v, want %v", params.ExpiresOn.Value, *tt.expiresOn)
			}
			if tt.expiresOn != nil && params.ExpiresOn.Value.Location() != time.UTC {
				t.Errorf("expires not in UTC: %v", params.ExpiresOn.Value)
			}

			var gotCIDRs []string
			for _, c := range params.Condition.Value.RequestIP.Value.In.Value {
				gotCIDRs = append(gotCIDRs, string(c))
			}
			if !reflect.DeepEqual(gotCIDRs, tt.cidrs) {
				t.Errorf("cidrs = %v, want %v", gotCIDRs, tt.cidrs)
			}
		})
	}
}

func TestExtractPolicyResources(t *testing.T) {
	tests := []struct {
		name string
		in   shared.TokenPolicyResourcesUnion
		want []string
	}{
		{
			name: "flat",
			in:   shared.TokenPolicyResourcesIAMResourcesTypeObjectString{"zone.a": "*", "zone.b": ""},
			want: []string{"zone.a=*", "zone.b"},
		},
		{
			name: "nested",
			in: shared.TokenPolicyResourcesIAMResourcesTypeObjectNested{
				"account.1": {"zone.a": "*"},
				"account.2": {},
			},
			want: []string{"account.1.zone.a=*", "account.2"},
		},
		{name: "nil", in: nil, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractPolicyResources(tt.in)
			sort.Strings(got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

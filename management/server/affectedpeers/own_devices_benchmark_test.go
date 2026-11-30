package affectedpeers_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	grpc "github.com/netbirdio/netbird/management/internals/shared/grpc"
	"github.com/netbirdio/netbird/management/server/affectedpeers"
	"github.com/netbirdio/netbird/management/server/types"
	nm "github.com/netbirdio/netbird/shared/management/networkmap"
	"github.com/netbirdio/netbird/shared/management/networkmap/nmdata"
)

func BenchmarkOwnDevices(b *testing.B) {
	for _, tc := range []struct {
		op string
		n  int
	}{{"enable", 10000}, {"enable", 20000}, {"enroll", 10000}, {"enroll", 20000}} {
		b.Run(fmt.Sprintf("%s/%d", tc.op, tc.n), func(t *testing.B) {
			op, n := tc.op, tc.n
			count := n
			enroll := op == "enroll"
			if enroll {
				count++
			}
			ids := make([]string, count)
			rule := &nmdata.PolicyRule{ID: "own-rule", Enabled: true, Action: "accept", Bidirectional: true, Protocol: "all", Sources: []string{"all"}, DestinationResource: nmdata.Resource{Type: "self"}}
			pol := &nmdata.Policy{ID: "own", PublicID: "100", Enabled: true, Rules: []*nmdata.PolicyRule{rule}}
			peers := make(map[string]*nmdata.Peer, count)
			validated := make(map[string]struct{}, count)
			owners := make(map[string]struct{})
			groupsByID := make(map[string]*nmdata.Group)
			for i := range count {
				id := fmt.Sprintf("p%05d", i)
				owner := fmt.Sprintf("u%05d", i/2)
				if i == n {
					owner = "u00000"
				}
				ids[i] = id
				key := sha256.Sum256([]byte(id))
				peers[id] = &nmdata.Peer{ID: id, UserID: owner, Key: base64.StdEncoding.EncodeToString(key[:]), IP: netip.AddrFrom4([4]byte{100, 100, byte(i >> 8), byte(i)}), DNSLabel: id, Meta: nmdata.PeerSystemMeta{WtVersion: "0.84.0"}}
				validated[id] = struct{}{}
				owners[owner] = struct{}{}
			}
			groupsByID["all"] = &nmdata.Group{ID: "all", PublicID: "1", Name: "All", Peers: ids}
			stored := &types.Policy{ID: "own", Enabled: true, Rules: []*types.PolicyRule{{Sources: []string{"all"}, Enabled: true, DestinationResource: types.Resource{Type: types.ResourceTypeSelf}}}}
			s := newPolicyBenchmarkStore(t, stored, ids, peers)
			change := affectedpeers.Change{Policies: []*types.Policy{stored}}
			if enroll {
				change = affectedpeers.Change{ChangedPeerIDs: []string{ids[n]}}
			}
			t.ReportAllocs()
			t.ResetTimer()
			for range t.N {
				snapshot := &nm.NetworkMapData{
					Network:         &nmdata.Network{Identifier: "net", Net: net.IPNet{IP: net.IPv4(100, 100, 0, 0), Mask: net.CIDRMask(16, 32)}, Serial: 2},
					AccountSettings: &nmdata.AccountSettingsInfo{}, DNSSettings: &nmdata.DNSSettings{},
					Peers: peers, Groups: groupsByID, ValidatedPeers: validated,
					AllowedUserIDs: owners, Policies: []*nmdata.Policy{pol},
				}
				snap, err := affectedpeers.Load(t.Context(), s, "account", change)
				if err != nil {
					t.Fatal(err)
				}
				recipients := snap.Expand(t.Context(), "account", change)
				if enroll {
					slices.Sort(recipients)
					if !slices.Equal(recipients, []string{ids[0], ids[1], ids[n]}) {
						t.Fatalf("unexpected recipients %v", recipients)
					}
				} else if len(recipients) != count {
					t.Fatalf("enable fanout %d", len(recipients))
				}

				total, full := 0, 0
				for _, id := range recipients {
					components := snapshot.GetPeerNetworkMapComponents(id, nmdata.CustomZone{})
					expected := 2
					if enroll && snapshot.Peers[id].UserID == "u00000" {
						expected = 3
					}
					if len(components.Peers) != expected {
						t.Fatal("incorrect cohort")
					}
					resp := grpc.ToComponentSyncResponse(t.Context(), nil, nil, nil, snapshot.Peers[id], nil, nil, components, "bench.test", nil, snapshot.AccountSettings, nil, nil, 0)

					if resp.NetworkMap != nil {
						full++
						if len(resp.NetworkMap.RemotePeers) != expected-1 {
							t.Fatal("incorrect remote count")
						}
					}
					payload, err := proto.Marshal(resp)
					if err != nil {
						t.Fatal(err)
					}
					total += len(payload)
				}
				t.ReportMetric(float64(total), "wire-B/op")
				t.ReportMetric(float64(full), "full-maps/op")
				t.ReportMetric(float64(len(recipients)), "maps/op")
			}
		})
	}
}

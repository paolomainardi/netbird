package affectedpeers_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	grpc "github.com/netbirdio/netbird/management/internals/shared/grpc"
	"github.com/netbirdio/netbird/management/server/affectedpeers"
	"github.com/netbirdio/netbird/management/server/store"
	"github.com/netbirdio/netbird/management/server/types"
	nm "github.com/netbirdio/netbird/shared/management/networkmap"
	"github.com/netbirdio/netbird/shared/management/networkmap/nmdata"
)

func BenchmarkPolicyGroupRefresh(b *testing.B) {
	for _, tc := range []struct {
		op string
		n  int
	}{{"gateway", 10000}, {"gateway", 20000}, {"dense", 1000}, {"dense", 2000}} {
		b.Run(fmt.Sprintf("%s/%d", tc.op, tc.n), func(t *testing.B) {
			op, n := tc.op, tc.n
			count := n

			ids := make([]string, count)
			rule := &nmdata.PolicyRule{ID: "bench-rule", Enabled: true, Action: "accept", Bidirectional: true, Protocol: "all", Sources: []string{"all"}, Destinations: []string{"targets"}}
			pol := &nmdata.Policy{ID: "bench", PublicID: "100", Enabled: true, Rules: []*nmdata.PolicyRule{rule}}
			peers := make(map[string]*nmdata.Peer, count)
			validated := make(map[string]struct{}, count)
			owners := make(map[string]struct{})
			groupsByID := make(map[string]*nmdata.Group)
			for i := range count {
				id := fmt.Sprintf("p%05d", i)
				owner := fmt.Sprintf("u%05d", i/2)

				ids[i] = id
				key := sha256.Sum256([]byte(id))
				peers[id] = &nmdata.Peer{ID: id, UserID: owner, Key: base64.StdEncoding.EncodeToString(key[:]), IP: netip.AddrFrom4([4]byte{100, 100, byte(i >> 8), byte(i)}), DNSLabel: id, Meta: nmdata.PeerSystemMeta{WtVersion: "0.84.0"}}
				validated[id] = struct{}{}
				owners[owner] = struct{}{}
			}
			groupsByID["all"] = &nmdata.Group{ID: "all", PublicID: "1", Name: "All", Peers: ids}
			stored := &types.Policy{ID: "bench", Enabled: true, Rules: []*types.PolicyRule{{Sources: []string{"all"}, Enabled: true, Destinations: []string{"targets"}}}}

			groups := map[string][]string{"targets": ids[:1]}
			if op == "dense" {
				rule.Sources = []string{"sources"}
				stored.Rules[0].Sources = rule.Sources
				groups["sources"] = ids[:n/2]
				groups["targets"] = ids[n/2:]
			}
			s := newPolicyBenchmarkStore(t, stored, ids, peers)
			db := s.(*store.SqlStore).GetDB()
			for gid, members := range groups {
				publicID := "2"
				if gid == "sources" {
					publicID = "3"
				}
				groupsByID[gid] = &nmdata.Group{ID: gid, Name: gid, PublicID: publicID, Peers: members}
				require.NoError(t, s.CreateGroup(t.Context(), &types.Group{ID: gid, AccountID: "account", Name: gid}))
				rows := make([]types.GroupPeer, 0, len(members))
				for _, id := range members {
					rows = append(rows, types.GroupPeer{AccountID: "account", GroupID: gid, PeerID: id})
				}
				require.NoError(t, db.CreateInBatches(rows, 100).Error)
			}
			change := affectedpeers.Change{Policies: []*types.Policy{stored}}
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
				if len(recipients) != count {
					t.Fatal("incorrect recipient count", len(recipients))
				}
				total, full := 0, 0
				for _, id := range recipients {
					components := snapshot.GetPeerNetworkMapComponents(id, nmdata.CustomZone{})
					expected := 2
					if op == "dense" {
						expected = n/2 + 1
					} else if id == ids[0] {
						expected = n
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

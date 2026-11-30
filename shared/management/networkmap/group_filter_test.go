package networkmap

import (
	"fmt"

	"testing"

	"github.com/netbirdio/netbird/shared/management/networkmap/nmdata"
	"github.com/stretchr/testify/require"
)

func TestFilterVisibleGroupPeersPreservesOrder(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		ids := make([]string, 1024)
		for i := range ids {
			ids[i] = fmt.Sprintf("peer-%d", (997*i)%1024)
		}
		if duplicate {
			ids[999] = ids[0]
		}
		group := &nmdata.Group{ID: "group", Peers: ids, Resources: []nmdata.Resource{{ID: "resource"}}}
		nmd := &NetworkMapData{Groups: map[string]*nmdata.Group{"group": group}}
		nmd.GetPeerGroups(ids[0])
		for _, visible := range []int{0, 1, 2, 60, 130, 1024} {
			peers := map[string]*nmdata.Peer{"outsider": {}}
			for i := 0; i < visible; i++ {
				peers[ids[(i*31)%len(ids)]] = &nmdata.Peer{}
			}
			want := make([]string, 0)
			for _, id := range ids {
				if _, ok := peers[id]; ok {
					want = append(want, id)
				}
			}
			groups := map[string]*nmdata.Group{"group": group}
			nmd.filterVisibleGroupPeers(groups, peers)
			require.Equal(t, want, groups["group"].Peers)
			require.Equal(t, group.Resources, groups["group"].Resources)
			if len(want) < len(ids) {
				groups["group"].Resources[0].ID = "changed"
				require.Equal(t, "resource", group.Resources[0].ID)
			}
		}
	}
}

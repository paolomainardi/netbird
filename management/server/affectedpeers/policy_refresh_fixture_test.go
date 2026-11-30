package affectedpeers_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/netbirdio/netbird/management/server/store"
	"github.com/netbirdio/netbird/management/server/types"
	"github.com/netbirdio/netbird/shared/management/networkmap/nmdata"
)

func newPolicyBenchmarkStore(t *testing.B, policy *types.Policy, ids []string, peers map[string]*nmdata.Peer) store.Store {
	t.Helper()
	ctx := t.Context()
	s, cleanup, err := store.NewTestStore(ctx, "", t.TempDir())
	require.NoError(t, err)
	t.Cleanup(cleanup)
	db := s.(*store.SqlStore).GetDB()
	require.NoError(t, db.Exec("INSERT INTO accounts (id) VALUES (?)", "account").Error)
	policy.AccountID = "account"
	policy.Rules[0].ID = "bench-rule"
	policy.Rules[0].PolicyID = policy.ID
	require.NoError(t, s.SavePolicy(ctx, policy))
	require.NoError(t, s.CreateGroup(ctx, &types.Group{ID: "all", AccountID: "account", Name: "All", Peers: ids}))
	rows := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		p := peers[id]
		rows = append(rows, map[string]any{"id": id, "account_id": "account", "user_id": p.UserID, "key": p.Key, "dns_label": id, "ip": `"` + p.IP.String() + `"`})
	}
	require.NoError(t, db.Table("peers").CreateInBatches(rows, 100).Error)
	members := make([]types.GroupPeer, 0, len(ids))
	for _, id := range ids {
		members = append(members, types.GroupPeer{AccountID: "account", GroupID: "all", PeerID: id})
	}
	require.NoError(t, db.CreateInBatches(members, 100).Error)
	return s
}

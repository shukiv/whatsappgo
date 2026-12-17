package whatsapp

import (
	"testing"

	"go.mau.fi/whatsmeow/types"
)

// In a group where only admins send, WhatsApp refuses anybody else's message
// with error 420, so the clients offer no message box there. The account is
// found among the admins by its phone address or its LID, and a community's
// announcement group lets its admins send like any other.
func TestOnlyAdminsSendWhereOnlyAdminsMaySend(t *testing.T) {
	selfPN := types.NewJID("972500000001", types.DefaultUserServer)
	selfLID := types.NewJID("111111111111111", types.HiddenUserServer)
	other := types.NewJID("972500000002", types.DefaultUserServer)
	group := func(announce bool, people ...types.GroupParticipant) *types.GroupInfo {
		info := &types.GroupInfo{Participants: people}
		info.IsAnnounce = announce
		return info
	}
	admin := types.GroupParticipant{JID: other, IsAdmin: true}
	for _, each := range []struct {
		name string
		info *types.GroupInfo
		want bool
	}{
		{"everybody sends", group(false, types.GroupParticipant{JID: selfPN}, admin), true},
		{"only admins, and this account is one", group(true, types.GroupParticipant{JID: selfPN, IsAdmin: true}, admin), true},
		{"only admins, and this account owns it", group(true, types.GroupParticipant{JID: selfPN, IsSuperAdmin: true}), true},
		{"only admins, this account listed by its LID", group(true, types.GroupParticipant{JID: selfLID, PhoneNumber: selfPN, IsAdmin: true}), true},
		{"only admins, and this account is a member", group(true, types.GroupParticipant{JID: selfPN}, admin), false},
		{"only admins, and this account is not listed", group(true, admin), false},
		{"a community's announcements, run by this account", func() *types.GroupInfo {
			info := group(true, types.GroupParticipant{JID: selfPN, IsAdmin: true})
			info.IsDefaultSubGroup = true
			return info
		}(), true},
	} {
		if got := canSendInGroup(each.info, selfPN, selfLID); got != each.want {
			t.Errorf("%s: can send %v, want %v", each.name, got, each.want)
		}
	}
}

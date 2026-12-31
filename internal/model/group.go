package model

// GroupInfo is live membership metadata, kept separate from cheap local chat.info.
type GroupInfo struct {
	JID                string        `json:"jid"`
	Name               string        `json:"name"`
	Description        string        `json:"description"`
	CreatedAt          int64         `json:"created_at"`
	Creator            GroupMember   `json:"creator"`
	Participants       []GroupMember `json:"participants"`
	ParticipantCount   int           `json:"participant_count"`
	IsMember           bool          `json:"is_member"`
	CanAdd             bool          `json:"can_add"`
	CanInvite          bool          `json:"can_invite"`
	CanManage          bool          `json:"can_manage"`
	CanEditInfo        bool          `json:"can_edit_info"`
	CanEditPermissions bool          `json:"can_edit_permissions"`
	// CanSend is false where only admins may send and this account is not
	// one of them. WhatsApp refuses anything else sent there.
	CanSend bool `json:"can_send"`
	// Missing keys mean the server did not supply a known setting value.
	Permissions map[string]bool `json:"permissions,omitempty"`
}

type GroupMember struct {
	JID        string   `json:"jid"`
	Aliases    []string `json:"aliases"`
	Name       string   `json:"name"`
	Phone      string   `json:"phone,omitempty"`
	AvatarPath string   `json:"avatar_path,omitempty"`
	// The name this phone saved them under and its first name, and the
	// name they gave themselves, for lists that name people as WhatsApp does.
	ContactName      string `json:"contact_name,omitempty"`
	ContactFirstName string `json:"contact_first_name,omitempty"`
	PushName         string `json:"push_name,omitempty"`
	IsSelf           bool   `json:"is_self"`
	IsAdmin          bool   `json:"is_admin"`
	IsOwner          bool   `json:"is_owner"`
}

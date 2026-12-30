package whatsapp

import (
	"github.com/nyaruka/phonenumbers/v2"
	"go.mau.fi/whatsmeow/types"
)

// ownLID is this account's LID while it is linked.
func (c *Client) ownLID(userJID string) string {
	if userJID == "" || c.wa == nil || c.wa.Store == nil || c.wa.Store.LID.IsEmpty() {
		return ""
	}
	return c.wa.Store.LID.ToNonAD().String()
}

// ownPhone writes this account's number as WhatsApp does, from its address
// ("573112522689:3@s.whatsapp.net" gives "+57 311 2522689").
func ownPhone(userJID string) string {
	jid, err := types.ParseJID(userJID)
	if err != nil || jid.Server != types.DefaultUserServer {
		return ""
	}
	return displayPhone(jid.User)
}

// displayPhone writes a phone number the way WhatsApp does, in the
// international format of the number's own country: "+57 310 8863302" for
// 573108863302. It returns "" for anything that is not a phone number's
// digits - a LID's, or a masked number - so those are never shown as one.
// A number the metadata cannot place keeps its plain digits.
func displayPhone(digits string) string {
	if len(digits) < 6 || len(digits) > 15 {
		return ""
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return ""
		}
	}
	plus := "+" + digits
	number, err := phonenumbers.Parse(plus, "")
	if err != nil {
		return plus
	}
	return phonenumbers.Format(number, phonenumbers.INTERNATIONAL)
}

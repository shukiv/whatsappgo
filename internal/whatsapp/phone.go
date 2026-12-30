package whatsapp

import (
	"github.com/nyaruka/phonenumbers/v2"
)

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

package gateway

import (
	"context"
	"time"

	"github.com/shukiv/whatsappgo/internal/model"
)

// ProfileEditor is optional for offline and test gateways.
type ProfileEditor interface {
	SetProfileName(context.Context, string) error
}

// ProfilePhotoEditor changes only the connected account's photo. Removing it
// requires an explicit flag and no path; uploads use a prepared square JPEG.
type ProfilePhotoEditor interface {
	SetProfilePhoto(context.Context, string, bool) error
}

type AccountSettingsReader interface {
	OwnProfile(context.Context) (model.OwnProfile, error)
	StatusAudience(context.Context) (model.StatusAudience, error)
}

// ContactAboutReader reads the About text a person shows on their profile.
// It is empty when they have none or keep it from this account.
type ContactAboutReader interface {
	ContactAbout(context.Context, string) (string, error)
}

// AddressBookReader lists the people saved in this phone's address book.
type AddressBookReader interface {
	AddressBook(context.Context) ([]model.Contact, error)
}

type DefaultTimerEditor interface {
	SetDefaultDisappearingTimer(context.Context, time.Duration) error
}

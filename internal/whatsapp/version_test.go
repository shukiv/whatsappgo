package whatsapp

import (
	"context"
	"errors"
	"testing"

	waStore "go.mau.fi/whatsmeow/store"
)

func TestRefreshWAVersionTakesOnlyANewerVersion(t *testing.T) {
	builtIn := waStore.GetWAVersion()
	t.Cleanup(func() { waStore.SetWAVersion(builtIn) })
	newer := waStore.WAVersionContainer{builtIn[0], builtIn[1], builtIn[2] + 1}
	answer := func(v waStore.WAVersionContainer, err error) *Client {
		return &Client{latestWAVersion: func(context.Context) (waStore.WAVersionContainer, error) { return v, err }}
	}

	if answer(waStore.WAVersionContainer{}, errors.New("offline")).refreshWAVersion(context.Background()) {
		t.Fatal("a failed lookup changed the version")
	}
	if answer(waStore.WAVersionContainer{}, nil).refreshWAVersion(context.Background()) {
		t.Fatal("an empty answer changed the version")
	}
	if answer(builtIn, nil).refreshWAVersion(context.Background()) {
		t.Fatal("the version in use was reported as a change")
	}
	if waStore.GetWAVersion() != builtIn {
		t.Fatalf("version = %v, want the built-in %v kept", waStore.GetWAVersion(), builtIn)
	}
	if !answer(newer, nil).refreshWAVersion(context.Background()) {
		t.Fatal("a newer version was not taken")
	}
	if waStore.GetWAVersion() != newer {
		t.Fatalf("version = %v, want %v", waStore.GetWAVersion(), newer)
	}
}

func TestClientOutdatedSaysSoWhenNothingNewerExists(t *testing.T) {
	builtIn := waStore.GetWAVersion()
	t.Cleanup(func() { waStore.SetWAVersion(builtIn) })
	c := &Client{latestWAVersion: func(context.Context) (waStore.WAVersionContainer, error) { return builtIn, nil }}
	c.handleClientOutdated()
	status := c.Status()
	if status.State != "error" || status.Connected || status.LastError == "" {
		t.Fatalf("status = %+v, want an error that says the version was refused", status)
	}
}

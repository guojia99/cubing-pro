package wca

import (
	"encoding/base64"
	"strings"
)

var restrictedPlayerID = func() string {
	id, err := base64.StdEncoding.DecodeString("MjAxNlhVV0UwMg==")
	if err != nil {
		panic(err)
	}
	return string(id)
}()

func IsRestrictedPlayer(id string) bool {
	return strings.EqualFold(strings.TrimSpace(id), restrictedPlayerID)
}

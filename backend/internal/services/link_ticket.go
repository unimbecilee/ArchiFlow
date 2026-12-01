package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

var errTicketInvalid = errors.New("session expirée : rechargez la page")

type signedTicket struct {
	Purpose string          `json:"p"`
	Expires int64           `json:"e"`
	Data    json.RawMessage `json:"d"`
}

func ticketMAC(payload, binding string) string {
	key := []byte(os.Getenv("JWT_SECRET"))
	if len(key) == 0 {
		key = mfaFallbackKey
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("link-ticket:" + payload + ":" + binding))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// signTicket produit un jeton court lié à un usage et à un secret (ex. empreinte du mot de passe).
func signTicket(purpose, binding string, ttl time.Duration, data any) (string, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(signedTicket{Purpose: purpose, Expires: time.Now().Add(ttl).Unix(), Data: raw})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + ticketMAC(payload, binding), nil
}

func readTicket(ticket, purpose, binding string, out any) error {
	payload, mac, ok := strings.Cut(ticket, ".")
	if !ok || !hmac.Equal([]byte(mac), []byte(ticketMAC(payload, binding))) {
		return errTicketInvalid
	}
	body, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return errTicketInvalid
	}
	var t signedTicket
	if json.Unmarshal(body, &t) != nil || t.Purpose != purpose || time.Now().Unix() > t.Expires {
		return errTicketInvalid
	}
	return json.Unmarshal(t.Data, out)
}

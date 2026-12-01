package services

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// mfaChallengeTTL : délai accordé pour saisir le second facteur.
const mfaChallengeTTL = 5 * time.Minute

var mfaFallbackKey = func() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}()

func mfaChallengeMAC(payload string) string {
	key := []byte(os.Getenv("JWT_SECRET"))
	if len(key) == 0 {
		key = mfaFallbackKey
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("mfa-challenge:" + payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// NewMFAChallenge atteste que le mot de passe vient d'être vérifié pour cet utilisateur.
// passwordHash lie le jeton au mot de passe courant.
func NewMFAChallenge(userID uint, passwordHash string, now time.Time) string {
	payload := fmt.Sprintf("%d.%d", userID, now.Add(mfaChallengeTTL).Unix())
	return payload + "." + mfaChallengeMAC(payload+"."+passwordHash)
}

// ValidMFAChallenge vérifie le jeton émis par NewMFAChallenge.
func ValidMFAChallenge(token string, userID uint, passwordHash string, now time.Time) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != strconv.FormatUint(uint64(userID), 10) {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(parts[2]), []byte(mfaChallengeMAC(parts[0]+"."+parts[1]+"."+passwordHash)))
}

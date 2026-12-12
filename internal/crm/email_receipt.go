package crm

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
)

// Only the trusted host verifier may sign a final provider delivery event.
// The CRM receives a public key and never holds a signing credential.
func verifyEmailReceipt(tx *sql.Tx, c Config, a Action, in OutcomeInput) (string, error) {
	invalid := errors.New("invalid or untrusted email delivery proof")
	if a.Input.Channel != "email" || in.Outcome != "delivered" || len(in.EmailProof) > 1024 || len(c.Execution.EmailVerifier) > 2048 || strings.TrimSpace(in.ReceiptRef) != in.ReceiptRef {
		return "", invalid
	}
	der, err := base64.StdEncoding.DecodeString(c.Execution.EmailVerifier)
	if err != nil {
		return "", invalid
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", invalid
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok || key.N.BitLen() < 2048 || key.N.BitLen() > 4096 {
		return "", invalid
	}
	sig, err := base64.StdEncoding.DecodeString(in.EmailProof)
	if err != nil {
		return "", invalid
	}
	last := a.Attempts[len(a.Attempts)-1]
	msg := strings.Join([]string{"crm-email-delivered-v1", a.ID, a.PayloadHash, last.TokenHash, digest(in.ReceiptRef)}, "\n")
	h := sha256.Sum256([]byte(msg))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, h[:], sig) != nil {
		return "", invalid
	}
	var used bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM actions WHERE state='delivered'
 AND json_extract(CAST(payload AS TEXT),'$.attempts[#-1].email_verifier_sha256') IS NOT NULL
 AND json_extract(CAST(payload AS TEXT),'$.attempts[#-1].receipt_ref')=?)`, in.ReceiptRef).Scan(&used)
	if err != nil {
		return "", err
	}
	if used {
		return "", errors.New("delivery receipt already verified")
	}
	return digest(string(der)), nil
}

package sieve

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

type proofEnvelope struct {
	Operation   string          `json:"operation"`
	ResponseKey []byte          `json:"responseKey"`
	Data        json.RawMessage `json:"data"`
}

// Each private key is short-lived and consumed once, including across replicas.
func (s *Service) issueEncryptionKey(w http.ResponseWriter, r *http.Request) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	privateKeyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	id := rand.Text()
	if err = s.store.put(r.Context(), "jwe:"+id, string(privateKeyDER), time.Minute); err != nil {
		w.WriteHeader(503)
		return
	}
	writeJSON(w, 200, jose.JSONWebKey{Key: &key.PublicKey, KeyID: id, Use: "enc", Algorithm: string(jose.ECDH_ES)})
}

func (s *Service) decryptJWE(ctx context.Context, compactJWE string) ([]byte, int) {
	encrypted, err := jose.ParseEncryptedCompact(compactJWE, []jose.KeyAlgorithm{jose.ECDH_ES}, []jose.ContentEncryption{jose.A256GCM})
	if err != nil || !idPattern.MatchString(encrypted.Header.KeyID) || encrypted.Header.ExtraHeaders["zip"] != nil {
		return nil, 400
	}
	privateKeyDER, ok, err := s.store.take(ctx, "jwe:"+encrypted.Header.KeyID)
	if err != nil {
		return nil, 503
	}
	if !ok {
		return nil, 400
	}
	key, err := x509.ParseECPrivateKey([]byte(privateKeyDER))
	if err != nil {
		return nil, 503
	}
	plaintext, err := encrypted.Decrypt(key)
	if err != nil {
		return nil, 400
	}
	return plaintext, 0
}

func (s *Service) decryptProof(ctx context.Context, compactJWE, challengeID string) (proofEnvelope, int) {
	plaintext, status := s.decryptJWE(ctx, compactJWE)
	if status != 0 {
		return proofEnvelope{}, status
	}
	var envelope proofEnvelope
	if json.Unmarshal(plaintext, &envelope) != nil {
		return proofEnvelope{}, 400
	}
	if len(envelope.ResponseKey) != 32 || envelope.Operation != "sieve.verify/"+challengeID || len(envelope.Data) == 0 {
		return proofEnvelope{}, 400
	}
	if len(envelope.Data) > maxAnswerBytes {
		return proofEnvelope{}, 413
	}
	return envelope, 0
}

func encryptResponse(key, data []byte) (string, error) {
	encrypter, err := jose.NewEncrypter(jose.A256GCM, jose.Recipient{Algorithm: jose.DIRECT, Key: key}, nil)
	if err != nil {
		return "", err
	}
	sealed, err := encrypter.Encrypt(data)
	if err != nil {
		return "", err
	}
	return sealed.CompactSerialize()
}

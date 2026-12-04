package netease

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"strings"
)

const (
	weAPINonce      = "0CoJUm6Qyw8W8jud"
	weAPIIV         = "0102030405060708"
	weAPIPubKeyHex  = "010001"
	weAPIModulusHex = "00e0b509f6259df8642dbc35662901477df22677ec152b5ff68ace615bb7b725152b3ab17a876aea8a5aa76d2e417629ec4ee341f56135fccf695280104e0312ecbda92557c93870114af6c9d05c4f7f0c3685b7a46bee255932575cce10b424d813cfe4875d3e82047b97ddef52741d546b8e289dc6935b3ece0462db0a22b8e7"
	eAPIKey         = "e82ckenh8dichen8"
)

var (
	weAPIExponent = mustParseHexBigInt(weAPIPubKeyHex)
	weAPIModulus  = mustParseHexBigInt(weAPIModulusHex)
)

func mustParseHexBigInt(h string) *big.Int {
	v, ok := new(big.Int).SetString(h, 16)
	if !ok {
		panic("invalid hex constant: " + h)
	}
	return v
}

// encryptWeAPI encrypts a JSON payload into Netease weapi form fields (params & encSecKey).
func encryptWeAPI(payload any) (url.Values, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal weapi payload: %w", err)
	}
	secretKey, err := randomASCII(16)
	if err != nil {
		return nil, err
	}
	firstPass, err := aesCBCEncryptBase64(raw, []byte(weAPINonce), []byte(weAPIIV))
	if err != nil {
		return nil, err
	}
	params, err := aesCBCEncryptBase64([]byte(firstPass), secretKey, []byte(weAPIIV))
	if err != nil {
		return nil, err
	}
	encSecKey := rsaEncryptReversed(secretKey)

	form := url.Values{}
	form.Set("params", params)
	form.Set("encSecKey", encSecKey)
	return form, nil
}

func randomASCII(n int) ([]byte, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate random key: %w", err)
	}
	for i := range buf {
		buf[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return buf, nil
}

func aesCBCEncryptBase64(plain, key, iv []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	padded := pkcs7Pad(plain, block.BlockSize())
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(out), nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - len(data)%blockSize
	return append(append([]byte(nil), data...), bytes.Repeat([]byte{byte(pad)}, pad)...)
}

func rsaEncryptReversed(secret []byte) string {
	rev := make([]byte, len(secret))
	for i := range secret {
		rev[i] = secret[len(secret)-1-i]
	}
	m := new(big.Int).SetBytes(rev)
	c := new(big.Int).Exp(m, weAPIExponent, weAPIModulus)
	out := hex.EncodeToString(c.Bytes())
	if len(out) < 256 {
		out = string(bytes.Repeat([]byte{'0'}, 256-len(out))) + out
	}
	return out
}

// encryptEAPI encrypts a payload for Netease interface3 /eapi/* endpoints.
func encryptEAPI(apiPath string, payload any) (url.Values, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal eapi payload: %w", err)
	}
	digest := md5.Sum([]byte("nobody" + apiPath + "use" + string(raw) + "md5forencrypt"))
	plain := fmt.Sprintf("%s-36cd479b6b5-%s-36cd479b6b5-%s", apiPath, string(raw), hex.EncodeToString(digest[:]))
	encrypted, err := aesECBEncrypt([]byte(plain), []byte(eAPIKey))
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("params", strings.ToUpper(hex.EncodeToString(encrypted)))
	return form, nil
}

func aesECBEncrypt(plain, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	padded := pkcs7Pad(plain, block.BlockSize())
	out := make([]byte, len(padded))
	bs := block.BlockSize()
	for i := 0; i < len(padded); i += bs {
		block.Encrypt(out[i:i+bs], padded[i:i+bs])
	}
	return out, nil
}

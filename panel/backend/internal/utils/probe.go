package utils

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"time"
)

// MTProto connection probe.
//
// Implements the real MTProxy obfuscated2 handshake (dd / padded-intermediate
// transport, protocol tag 0xdddddddd) with the subscription secret folded into
// the AES-256-CTR key as SHA-256(init[8:40] || secret), then sends an
// unencrypted req_pq_multi and verifies the resPQ constructor + nonce echo.
// That is a genuine proof the proxy speaks MTProto with this secret, not just
// an open TCP port. (Not live-tested against a real MTProxy in this repo's CI
// environment — no Docker/Telegram endpoint available; see backend README.)

type ProbeResult struct {
	OK        bool   `json:"ok"`
	Level     string `json:"level"` // mtproto | tcp | fail
	Code      string `json:"code"`
	LatencyMs int64  `json:"latency_ms"`
	Detail    string `json:"detail"`
}

const (
	ctorReqPQMulti = 0xbe7e8ef1
	ctorResPQ      = 0x05162463
)

func ProbeMTProxy(host string, port int, secretHex string, timeout time.Duration) ProbeResult {
	start := time.Now()
	res := ProbeResult{Level: "fail", Code: "unreachable"}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		res.Detail = "TCP connect failed: " + err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	defer conn.Close()
	res.Level = "tcp"
	res.Code = "tcp_open"
	_ = conn.SetDeadline(time.Now().Add(timeout))

	secret, err := hex.DecodeString(secretHex)
	if err != nil || len(secret) != 16 {
		res.Code = "bad_secret"
		res.Detail = "stored secret is not 16 bytes hex"
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}

	// Build the 64-byte obfuscated2 init payload. First bytes must avoid
	// values that look like HTTP/other protocols.
	init := make([]byte, 64)
	for {
		if _, err := rand.Read(init); err != nil {
			res.Detail = err.Error()
			return res
		}
		first := binary.LittleEndian.Uint32(init[0:4])
		if init[0] == 0xef || first == 0x44414548 /*HEAD*/ || first == 0x54534f50 /*POST*/ ||
			first == 0x20544547 /*GET */ || first == 0x4954504f /*OPTI*/ ||
			first == 0xeeeeeeee || first == 0xdddddddd || first == 0x02010316 {
			continue
		}
		break
	}
	binary.LittleEndian.PutUint32(init[56:60], 0xdddddddd) // padded intermediate (dd)
	binary.LittleEndian.PutUint32(init[60:64], 2)          // DC id (any valid DC)

	keyHash := sha256.Sum256(append(append([]byte{}, init[8:40]...), secret...))
	block, err := aes.NewCipher(keyHash[:])
	if err != nil {
		res.Detail = err.Error()
		return res
	}
	iv := init[40:56]
	enc := cipher.NewCTR(block, iv)
	dec := cipher.NewCTR(block, iv)

	encInit := make([]byte, 64)
	enc.XORKeyStream(encInit, init)
	// First 56 bytes go on the wire in clear so the server can derive the key.
	wire := append(append([]byte{}, init[:56]...), encInit[56:64]...)

	// req_pq_multi unencrypted message: auth_key_id=0, message_id, length, ctor, nonce.
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		res.Detail = err.Error()
		return res
	}
	body := make([]byte, 0, 20)
	var tmp [4]byte
	binary.LittleEndian.PutUint32(tmp[:], ctorReqPQMulti)
	body = append(body, tmp[:]...)
	body = append(body, nonce...)

	msg := make([]byte, 0, 20+len(body))
	msg = append(msg, make([]byte, 8)...) // auth_key_id = 0
	msgID := uint64(time.Now().Unix()) << 32
	var idb [8]byte
	binary.LittleEndian.PutUint64(idb[:], msgID)
	msg = append(msg, idb[:]...)
	binary.LittleEndian.PutUint32(tmp[:], uint32(len(body)))
	msg = append(msg, tmp[:]...)
	msg = append(msg, body...)

	// Padded-intermediate framing: 4-byte little-endian length, then payload.
	frame := make([]byte, 4)
	binary.LittleEndian.PutUint32(frame, uint32(len(msg)))
	payload := append(frame, msg...)
	encPayload := make([]byte, len(payload))
	enc.XORKeyStream(encPayload, payload)

	if _, err := conn.Write(append(wire, encPayload...)); err != nil {
		res.Code = "write_failed"
		res.Detail = err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}

	// Response stream: decryptor skips the 64-byte init keystream.
	dec.XORKeyStream(make([]byte, 64), make([]byte, 64))

	readDec := func(n int) ([]byte, error) {
		buf := make([]byte, n)
		if _, err := io.ReadFull(conn, buf); err != nil {
			return nil, err
		}
		out := make([]byte, n)
		dec.XORKeyStream(out, buf)
		return out, nil
	}

	lenBuf, err := readDec(4)
	if err != nil {
		res.Code = "no_response"
		res.Detail = "no MTProto response (wrong secret, TAG-only proxy, or not an MTProxy): " + err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	respLen := binary.LittleEndian.Uint32(lenBuf)
	if respLen < 20 || respLen > 1<<20 {
		res.Code = "bad_frame"
		res.Detail = fmt.Sprintf("invalid response frame length %d", respLen)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	resp, err := readDec(int(respLen))
	if err != nil {
		res.Code = "truncated"
		res.Detail = err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	res.LatencyMs = time.Since(start).Milliseconds()
	// resp: auth_key_id(8) message_id(8) length(4) ctor(4) nonce(16) ...
	if len(resp) < 20+4+16 {
		res.Code = "short_response"
		res.Detail = "response too short for resPQ"
		return res
	}
	ctor := binary.LittleEndian.Uint32(resp[20:24])
	if ctor != ctorResPQ {
		res.Code = "unexpected_constructor"
		res.Detail = fmt.Sprintf("expected resPQ 0x%08x, got 0x%08x", ctorResPQ, ctor)
		return res
	}
	if string(resp[24:40]) != string(nonce) {
		res.Code = "nonce_mismatch"
		res.Detail = "resPQ nonce does not match request nonce"
		return res
	}
	res.OK = true
	res.Level = "mtproto"
	res.Code = "respq_ok"
	res.Detail = "MTProto resPQ nonce verified with this secret"
	return res
}

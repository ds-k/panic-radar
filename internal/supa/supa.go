// Package supa: DB 드라이버 없이 Supabase(PostgREST)를 REST로 쓰는 작은 클라이언트
package supa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	base, key string
	http      *http.Client
}

func New(baseURL, serviceKey string) (*Client, error) {
	if baseURL == "" || serviceKey == "" {
		return nil, errors.New("SUPABASE_URL, SUPABASE_SERVICE_ROLE_KEY가 필요해요")
	}
	return &Client{
		base: strings.TrimRight(baseURL, "/") + "/rest/v1",
		key:  serviceKey,
		http: &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// Do: path는 "/news?select=id" 처럼 /rest/v1 뒤쪽. prefer는 Prefer 헤더 값.
func (c *Client) Do(ctx context.Context, method, path string, body any, prefer string) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("apikey", c.key)
	// 예전 service_role 키(JWT)만 Authorization에 넣어요. 새 sb_secret_ 키는 apikey 헤더만으로 충분해요
	if strings.HasPrefix(c.key, "eyJ") {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	req.Header.Set("Content-Type", "application/json")
	if prefer != "" {
		req.Header.Set("Prefer", prefer)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
	if resp.StatusCode >= 300 {
		msg := string(out)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, fmt.Errorf("%s %s → HTTP %d: %s", method, strings.SplitN(path, "?", 2)[0], resp.StatusCode, msg)
	}
	return out, nil
}

// InList: id=in.(1,2,3) 필터 값
func InList(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return "in.(" + strings.Join(parts, ",") + ")"
}

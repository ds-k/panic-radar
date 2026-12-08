package main

// 텔레그램 날씨 알림 (무료, 기본 꺼짐)
//
//	TELEGRAM_BOT_TOKEN=123:abc   # @BotFather에서 봇을 만들면 받아요
//	TELEGRAM_CHAT_ID=12345678    # 봇에게 말을 건 뒤 getUpdates로 확인
//	SITE_URL=https://stock-weather-ten.vercel.app
//
// 시장 날씨가 비·폭풍·폭염으로 "나빠질 때만" 한 번 보내요. 같은 날씨가 계속되면 조용해요.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// 날씨가 얼마나 나쁜지 (폭염은 비와 같은 수준의 경고로 봐요)
var weatherRank = map[string]int{"sunny": 0, "partly_cloudy": 1, "cloudy": 2, "rain": 3, "heatwave": 3, "storm": 4}

var marketKo = map[string]string{"ALL": "전체 시장", "KR": "국내주식", "US": "미국주식", "CRYPTO": "코인"}

// WeatherAlerts: 이전 날씨 대비 경고 단계(비 이상)로 바뀐 시장만 문장으로
func WeatherAlerts(prev map[string]string, cur []MarketRow, siteURL string) []string {
	var out []string
	for _, m := range cur {
		now := m.Weather.Code
		before, seen := prev[m.Market]
		if !seen || before == now || weatherRank[now] < 3 {
			continue
		}
		if weatherRank[now] <= weatherRank[before] && !(now == "heatwave" && before != "heatwave") {
			continue // 폭풍 → 비 처럼 나아지는 중이면 알리지 않아요
		}
		msg := fmt.Sprintf("%s %s 날씨가 %s(으)로 바뀌었어요\n%s · 하락 위험 %d · 공포·탐욕 %d",
			m.Weather.Emoji, marketKo[m.Market], m.Weather.Label, m.Weather.Summary, m.DropRisk, m.FearGreed)
		if siteURL != "" {
			msg += "\n" + strings.TrimRight(siteURL, "/")
		}
		msg += "\n※ 참고용 지표이며 투자 권유가 아니에요"
		out = append(out, msg)
	}
	return out
}

type Notifier struct {
	Token, ChatID, BaseURL string
	c                      *http.Client
}

// NewNotifierFromEnv: 키가 없으면 nil (알림 꺼짐)
func NewNotifierFromEnv() *Notifier {
	t, id := os.Getenv("TELEGRAM_BOT_TOKEN"), os.Getenv("TELEGRAM_CHAT_ID")
	if t == "" || id == "" {
		return nil
	}
	return &Notifier{Token: t, ChatID: id, BaseURL: "https://api.telegram.org", c: &http.Client{Timeout: 10 * time.Second}}
}

func (n *Notifier) Send(ctx context.Context, text string) error {
	form := url.Values{"chat_id": {n.ChatID}, "text": {text}, "disable_web_page_preview": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.BaseURL+"/bot"+n.Token+"/sendMessage",
		strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := n.c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.OK {
		return fmt.Errorf("텔레그램 전송 실패: HTTP %d %s", resp.StatusCode, r.Description)
	}
	return nil
}

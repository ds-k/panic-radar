// 패닉레이더 뉴스 수집기
//
//	go run ./collector -dry          # DB 없이 결과만 출력
//	go run ./collector -once         # 한 번 수집 후 종료 (cron/GitHub Actions)
//	go run ./collector -every 5m     # 상주하며 주기적으로 수집
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // 서버에 tzdata가 없어도 Asia/Seoul 파싱 가능
)

func main() {
	once := flag.Bool("once", false, "한 번만 수집하고 종료")
	every := flag.Duration("every", 5*time.Minute, "반복 수집 주기")
	dry := flag.Bool("dry", false, "DB에 저장하지 않고 표준출력으로 결과 확인")
	flag.Parse()

	loadDotEnv(".env")
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var st Store
	if *dry {
		st = &StdoutStore{}
	} else {
		s, err := NewSupabase(cfg.SupabaseURL, cfg.SupabaseKey)
		if err != nil {
			log.Fatalf("Supabase 설정 확인: %v (DB 없이 보려면 -dry)", err)
		}
		st = s
	}

	d := NewDeduper(cfg.SimThreshold, cfg.MaxAge)
	if err := st.Warm(ctx, d); err != nil {
		log.Printf("최근 뉴스 불러오기 실패(중복 판정이 느슨해질 수 있음): %v", err)
	}

	runOnce(ctx, cfg, st, d)
	if *once {
		return
	}
	t := time.NewTicker(*every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Println("종료합니다")
			return
		case <-t.C:
			runOnce(ctx, cfg, st, d)
		}
	}
}

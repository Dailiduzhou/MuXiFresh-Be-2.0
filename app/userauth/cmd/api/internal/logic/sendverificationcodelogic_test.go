package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/common/code"
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/common/mailer"
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/config"
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/svc"
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/types"
	"MuXiFresh-Be-2.0/common/globalKey"
	"MuXiFresh-Be-2.0/common/xerr"

	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

func newSendVerificationCodeLogic(t *testing.T, queue *mailer.Mailer) (*SendVerificationCodeLogic, *miniredis.Miniredis) {
	t.Helper()

	server := miniredis.RunT(t)
	cfg := config.Config{
		EmailCodeExpired: 10,
		CaptchaConf:      &config.CaptchaConf{},
	}
	svcCtx := &svc.ServiceContext{
		Config:      cfg,
		Mailer:      queue,
		RedisClient: redis.MustNewRedis(redis.RedisConf{Host: server.Addr(), Type: "node"}),
	}
	// code.Load 注入的是包级 Redis 客户端，同一进程内后续用例会复用最新值。
	code.Load(cfg, svcCtx)

	return NewSendVerificationCodeLogic(context.Background(), svcCtx), server
}

func TestSendVerificationCodeRollsBackWhenQueueClosed(t *testing.T) {
	queue := mailer.NewWithSender(1, 1, func(mailbox, typ, code string, expireMinutes int) error { return nil })
	queue.Close()

	logic, server := newSendVerificationCodeLogic(t, queue)

	_, err := logic.SendVerificationCode(&types.SendEmailCodeReq{
		Email: "user@example.com",
		Type:  globalKey.Register,
	})
	if err == nil {
		t.Fatal("expected an error when the queue is closed")
	}

	var codeErr *xerr.CodeError
	if !errors.As(err, &codeErr) {
		t.Fatalf("expected a CodeError for the client, got %T: %v", err, err)
	}
	// 固定文案，确保队列实现细节不会直接泄露给前端。
	const wantMsg = "邮件发送繁忙，请稍后重试"
	if codeErr.GetErrMsg() != wantMsg {
		t.Fatalf("unexpected client-facing message: %q", codeErr.GetErrMsg())
	}

	if server.Exists(globalKey.Register + "user@example.com") {
		t.Fatal("verification code must be rolled back when it cannot be enqueued")
	}
}

func TestSendVerificationCodeKeepsCodeWhenEnqueued(t *testing.T) {
	// 注入空发送器，避免用例触发真实 SMTP 与重试退避；顺带断言有效期来自配置。
	gotExpire := make(chan int, 1)
	queue := mailer.NewWithSender(1, 1, func(mailbox, typ, code string, expireMinutes int) error {
		gotExpire <- expireMinutes
		return nil
	})
	t.Cleanup(queue.Close)

	logic, server := newSendVerificationCodeLogic(t, queue)

	if _, err := logic.SendVerificationCode(&types.SendEmailCodeReq{
		Email: "user@example.com",
		Type:  globalKey.Register,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !server.Exists(globalKey.Register + "user@example.com") {
		t.Fatal("verification code must stay after a successful enqueue")
	}

	select {
	case expire := <-gotExpire:
		if expire != 10 { // 测试配置里的 EmailCodeExpired
			t.Fatalf("mail must carry the configured TTL, got %d minutes", expire)
		}
	case <-time.After(time.Second):
		t.Fatal("message was not delivered")
	}
}

func TestSendVerificationCodeInvalidType(t *testing.T) {
	// nil 队列能确保非法请求从未触达入队逻辑。
	logic, server := newSendVerificationCodeLogic(t, nil)
	for _, typ := range []string{"", "captcha", "REGISTER", "register ", "used:register"} {
		_, err := logic.SendVerificationCode(&types.SendEmailCodeReq{Email: "valid@example.com", Type: typ})
		var ce *xerr.CodeError
		if !errors.As(err, &ce) || ce.GetErrCode() != xerr.REUQEST_PARAM_ERROR || len(server.Keys()) != 0 {
			t.Fatalf("type=%q: err=%v keys=%v", typ, err, server.Keys())
		}
	}
}

func TestSendVerificationCodeQuota(t *testing.T) {
	queue := mailer.NewWithSender(32, 1, func(string, string, string, int) error { return nil })
	t.Cleanup(queue.Close)
	logic, server := newSendVerificationCodeLogic(t, queue)
	send := func(typ, email string, limited bool) {
		t.Helper()
		_, err := logic.SendVerificationCode(&types.SendEmailCodeReq{Email: email, Type: typ})
		var ce *xerr.CodeError
		if limited {
			if !errors.As(err, &ce) || ce.GetErrCode() != xerr.TOO_MANY_REQUESTS_ERROR || ce.GetErrMsg() != "验证码发送过于频繁，请稍后再试" {
				t.Fatalf("expected rate limit, got %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	const email = "user@example.com"
	send(globalKey.Register, " user@EXAMPLE.COM ", false)
	send(globalKey.SetEmail, email, true)
	send(globalKey.SetPassword, "other@example.com", false)
	server.FastForward(59 * time.Second)
	send(globalKey.SetPassword, email, true)
	if server.Exists(globalKey.SetPassword+email) || server.Exists(globalKey.SetEmail+email) {
		t.Fatal("blocked request wrote a code")
	}
	server.FastForward(time.Second)
	for i := 1; i < 10; i++ {
		send(globalKey.SetEmail, email, false)
		server.FastForward(time.Minute)
	}
	send(globalKey.Register, email, true)
	server.FastForward(50 * time.Minute)
	send(globalKey.Register, email, false)
}

func TestSendVerificationCodeRefundAllowsRetry(t *testing.T) {
	for _, closed := range []bool{true, false} {
		queue := mailer.NewWithSender(2, 1, func(string, string, string, int) error { return nil })
		t.Cleanup(queue.Close)
		logic, server := newSendVerificationCodeLogic(t, queue)
		req := &types.SendEmailCodeReq{Email: "user@example.com", Type: globalKey.SetPassword}
		if closed {
			queue.Close()
		} else {
			// 让 SETEX 拒绝写入，配额脚本仍正常执行。
			code.EmailCodeExpired = 0
		}
		_, err := logic.SendVerificationCode(req)
		code.EmailCodeExpired = 10
		if err == nil || len(server.Keys()) != 0 {
			t.Fatalf("closed=%v err=%v keys=%v", closed, err, server.Keys())
		}
		if closed {
			logic.svcCtx.Mailer = mailer.NewWithSender(1, 1, func(string, string, string, int) error { return nil })
			t.Cleanup(logic.svcCtx.Mailer.Close)
		}
		if _, err := logic.SendVerificationCode(req); err != nil {
			t.Fatalf("immediate retry failed: %v", err)
		}
	}
}

func TestSendVerificationCodeRollbackAfterCancellation(t *testing.T) {
	logic, server := newSendVerificationCodeLogic(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logic.ctx = ctx
	const email = "user@example.com"
	if ok, err := code.ReserveEmailSend(ctx, email, "request"); err != nil || !ok {
		t.Fatalf("reserve: %v %v", ok, err)
	}
	if err := code.SetEmailCode(globalKey.Register, email, "ABC123"); err != nil {
		t.Fatal(err)
	}
	cancel()
	logic.rollback(email, globalKey.Register, "ABC123", "request", code.PreviousEmailCode{})
	if len(server.Keys()) != 0 {
		t.Fatalf("rollback left keys: %v", server.Keys())
	}
}

func TestQueueFullRestoresPreviousCode(t *testing.T) {
	started, release := make(chan string, 2), make(chan struct{})
	queue := mailer.NewWithSender(1, 1, func(_, _, v string, _ int) error { started <- v; <-release; return nil })
	defer queue.Close()
	defer close(release)
	l, server := newSendVerificationCodeLogic(t, queue)
	req := &types.SendEmailCodeReq{Type: globalKey.Register, Email: "user@example.com"}
	if _, err := l.SendVerificationCode(req); err != nil {
		t.Fatal(err)
	}
	var first string
	select {
	case first = <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("sender did not start")
	}
	if err := queue.Enqueue(mailer.Message{}); err != nil {
		t.Fatal(err)
	}
	server.FastForward(time.Minute)
	if _, err := l.SendVerificationCode(req); err == nil {
		t.Fatal("expected full queue")
	}
	key := req.Type + req.Email
	if ttl := server.TTL(key); ttl != 9*time.Minute {
		t.Fatal(ttl)
	}
	if !code.VerifyEmailCode(req.Type, req.Email, first) {
		t.Fatal("first code should still be valid")
	}
}

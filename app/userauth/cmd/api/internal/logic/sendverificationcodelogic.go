package logic

import (
	"context"
	"time"

	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/common/code"
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/common/mailer"
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/svc"
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/types"
	"MuXiFresh-Be-2.0/common/globalKey"
	"MuXiFresh-Be-2.0/common/tool"
	"MuXiFresh-Be-2.0/common/xerr"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type SendVerificationCodeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewSendVerificationCodeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SendVerificationCodeLogic {
	return &SendVerificationCodeLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// SendVerificationCode 生成验证码并同步写入 Redis，然后交给进程内队列投递邮件。
// 队列满或已关闭时回滚验证码，保证接口返回成功必然对应一个可校验的码。
func (l *SendVerificationCodeLogic) SendVerificationCode(req *types.SendEmailCodeReq) (resp *types.SendEmailCodeResp, err error) {
	switch req.Type {
	case globalKey.Register, globalKey.SetPassword, globalKey.SetEmail:
	default:
		return nil, xerr.NewErrCode(xerr.REUQEST_PARAM_ERROR)
	}
	email, err := tool.ValidateEmail(req.Email)
	if err != nil {
		return nil, err
	}
	requestID := uuid.NewString()
	allowed, err := code.ReserveEmailSend(l.ctx, email, requestID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, xerr.NewErrCode(xerr.TOO_MANY_REQUESTS_ERROR)
	}

	randCode := tool.RandStringBytes(6)
	previous, err := code.SetEmailCodeWithPrevious(l.ctx, req.Type, email, randCode)
	if err != nil {
		l.rollback(email, req.Type, randCode, requestID, previous)
		return nil, err
	}

	body := mailer.Message{
		Email:         email,
		Type:          req.Type,
		RandCode:      randCode,
		ExpireMinutes: code.EmailCodeExpired,
	}

	if err = l.svcCtx.Mailer.Enqueue(body); err != nil {
		l.rollback(email, req.Type, randCode, requestID, previous)
		// 队列满/已关闭是运维状态而非用户输入问题，日志记细节，
		// 返回给前端的是稳定文案，避免把队列实现泄露成提示语。
		l.Errorf("enqueue verification email for type %s failed: %v", req.Type, err)
		return nil, xerr.NewErrCodeMsg(xerr.SERVER_COMMON_ERROR, "邮件发送繁忙，请稍后重试")
	}

	return &types.SendEmailCodeResp{Flag: true}, nil
}

// 写码或入队失败后只清理自己的验证码与配额，允许用户立即重试。
func (l *SendVerificationCodeLogic) rollback(email, codeType, randCode, requestID string, previous code.PreviousEmailCode) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 3*time.Second)
	defer cancel()
	if err := code.RollbackEmailCodeCtx(ctx, codeType, email, randCode, previous); err != nil {
		l.Errorf("rollback verification code for type %s failed: %v", codeType, err)
	}
	if err := code.RefundEmailSend(ctx, email, requestID); err != nil {
		l.Errorf("refund verification quota for type %s failed: %v", codeType, err)
	}
}

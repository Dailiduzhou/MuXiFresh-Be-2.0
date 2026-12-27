package logic

import (
	"context"
	"errors"

	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/internal/svc"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/pb"
	"MuXiFresh-Be-2.0/app/userauth/model"
	"MuXiFresh-Be-2.0/common/tool"

	"github.com/zeromicro/go-zero/core/logx"
)

type LoginLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewLoginLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginLogic {
	return &LoginLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *LoginLogic) Login(in *pb.LoginVerifyReq) (*pb.LoginVerifyResp, error) {
	if err := tool.ValidatePassword(in.Password); err != nil {
		return nil, err
	}
	userAuth, err := l.svcCtx.UserAuthClient.FindOneByEmail(l.ctx, tool.NormalizeEmail(in.Email))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			tool.EqualizePasswordTiming()
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	legacy := len(userAuth.Password) == 32
	if !tool.VerifyPassword(in.Password, userAuth.Password) {
		if legacy {
			tool.EqualizePasswordTiming()
		}
		return nil, model.ErrNotFound
	}
	if legacy {
		if err := l.upgradePassword(userAuth, in.Password); err != nil {
			l.Errorf("password upgrade for %s failed: %v", userAuth.ID.Hex(), err)
		}
	}
	return &pb.LoginVerifyResp{ID: userAuth.UserInfoID.Hex()}, nil
}

func (l *LoginLogic) upgradePassword(auth *model.UserAuth, password string) error {
	hash, err := tool.HashPassword(password)
	if err != nil {
		return err
	}
	result, err := l.svcCtx.UserAuthClient.UpgradePassword(l.ctx, auth.ID, auth.Password, hash)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return model.ErrNotFound
	}
	return nil
}

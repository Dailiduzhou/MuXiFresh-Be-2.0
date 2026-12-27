package logic

import (
	"context"
	"errors"
	"time"

	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/internal/svc"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/pb"
	"MuXiFresh-Be-2.0/app/userauth/model"
	"MuXiFresh-Be-2.0/common/globalKey"
	"MuXiFresh-Be-2.0/common/tool"
	"MuXiFresh-Be-2.0/common/xerr"

	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

type RegisterLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewRegisterLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RegisterLogic {
	return &RegisterLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *RegisterLogic) Register(in *pb.RegisterDataReq) (*pb.RegisterDataResp, error) {
	hash, err := tool.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	email := tool.NormalizeEmail(in.Email)
	userInfo := &model.UserInfo{
		Avatar:    l.svcCtx.Config.DefaultUserInfo.Avatar,
		NickName:  l.svcCtx.Config.DefaultUserInfo.NickName + "_" + tool.RandStringBytes(6),
		Email:     email,
		StudentID: globalKey.NULL,
		UserType:  globalKey.Freshman,
		UpdateAt:  time.Now(),
		CreateAt:  time.Now(),
	}
	if err := l.svcCtx.UserInfoClient.Insert(l.ctx, userInfo); err != nil {
		if model.IsDuplicateKey(err) {
			return nil, xerr.NewErrCode(xerr.EMAIL_REGISTERED_ERROR)
		}
		return nil, err
	}
	if err := l.svcCtx.UserAuthClient.Insert(l.ctx, &model.UserAuth{
		Email:      email,
		Password:   hash,
		UserInfoID: userInfo.ID,
		UpdateAt:   time.Now(),
		CreateAt:   time.Now(),
	}); err != nil {
		duplicate := model.IsDuplicateKey(err)
		l.rollbackRegistration(userInfo.ID, duplicate)
		if duplicate {
			return nil, xerr.NewErrCode(xerr.EMAIL_REGISTERED_ERROR)
		}
		return nil, err
	}
	return &pb.RegisterDataResp{
		ID: userInfo.ID.String()[10:34],
	}, nil
}

// 超时等错误不能证明 Insert 未落库。先按本次生成的用户 ID 查证，
// 确认没有登录记录或已成功清理后，才可删除 userinfo。
func (l *RegisterLogic) rollbackRegistration(uid primitive.ObjectID, duplicate bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 5*time.Second)
	defer cancel()
	if !duplicate {
		auth, err := l.svcCtx.UserAuthClient.FindOneByUserId(ctx, uid)
		switch {
		case errors.Is(err, model.ErrNotFound):
			// 确认未写入，直接清理 userinfo。
		case err != nil:
			l.Errorf("register rollback lookup userauth for %s failed, keeping userinfo: %v", uid.Hex(), err)
			return
		default:
			n, err := l.svcCtx.UserAuthClient.Delete(ctx, auth.ID.Hex())
			if err != nil || n != 1 {
				l.Errorf("register rollback userauth %s failed, keeping userinfo %s: deleted=%d err=%v", auth.ID.Hex(), uid.Hex(), n, err)
				return
			}
		}
	}
	if _, err := l.svcCtx.UserInfoClient.Delete(ctx, uid.Hex()); err != nil {
		l.Errorf("register rollback userinfo %s failed: %v", uid.Hex(), err)
	}
}

package logic

import (
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/internal/svc"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/pb"
	"MuXiFresh-Be-2.0/app/userauth/model"
	"MuXiFresh-Be-2.0/common/tool"
	"context"
	"errors"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

type SetEmailLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSetEmailLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SetEmailLogic {
	return &SetEmailLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *SetEmailLogic) SetEmail(in *pb.SetEmailReq) (*pb.SetEmailResp, error) {

	uid, err := primitive.ObjectIDFromHex(in.UserId)
	if err != nil {
		return nil, err
	}
	email := tool.NormalizeEmail(in.Email)

	// 占用检查：目标邮箱若已属于其他账号则拒绝（唯一索引作为并发兜底）。
	existing, err := l.svcCtx.UserInfoClient.FindByEmail(l.ctx, email)
	if err == nil && !existing.ID.IsZero() && existing.ID != uid {
		return nil, errors.New("邮箱已被占用")
	}
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}

	old, err := l.svcCtx.UserAuthClient.FindOneByUserId(l.ctx, uid)
	if err != nil {
		return nil, err
	}

	res, err := l.svcCtx.UserAuthClient.UpdateByUserId(l.ctx, &model.UserAuth{
		Email:      email,
		UserInfoID: uid,
	})
	if err != nil {
		if model.IsDuplicateKey(err) {
			return nil, errors.New("邮箱已被占用")
		}
		return nil, err
	}

	if res.MatchedCount == 0 {
		return nil, model.ErrNotFound
	}

	res, err = l.svcCtx.UserInfoClient.UpdateEmailByID(l.ctx, uid, email)
	if err == nil && res.MatchedCount == 0 {
		err = model.ErrNotFound
	}
	if err != nil {
		// 其他请求可能已再次改绑，只有邮箱仍是本次写入值时才能回滚。
		ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 5*time.Second)
		defer cancel()
		if _, rbErr := l.svcCtx.UserAuthClient.UpdateEmailByUserIDIfMatch(ctx, uid, email, old.Email); rbErr != nil {
			l.Errorf("setemail rollback userauth %s failed: %v", uid.Hex(), rbErr)
		}
		// 并发下另一账号已占用该邮箱：与 userauth 分支一致，返回友好错误而非
		// 泄露索引名/E11000 细节的原始驱动错误。
		if model.IsDuplicateKey(err) {
			return nil, errors.New("邮箱已被占用")
		}
		return nil, err
	}
	return &pb.SetEmailResp{
		Flag: true,
	}, nil
}

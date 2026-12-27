package logic

import (
	"context"
	"errors"

	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/internal/svc"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/pb"
	"MuXiFresh-Be-2.0/app/userauth/model"
	"MuXiFresh-Be-2.0/common/tool"

	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

type SetStudentIDLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSetStudentIDLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SetStudentIDLogic {
	return &SetStudentIDLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *SetStudentIDLogic) SetStudentID(in *pb.SetStudentIDReq) (*pb.SetStudentIDResp, error) {

	//是否绑定
	_, err := l.svcCtx.UserInfoClient.FindByStudentID(l.ctx, in.StudentID)
	if err == nil {
		return nil, errors.New("the student_id  already bind")
	}
	if !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	//一站式登录
	if !tool.CCNULoginWithContext(l.ctx, in.StudentID, in.Password) {
		return nil, errors.New("student_id or password is wrong")
	}
	return l.bindStudentID(in)
}

func (l *SetStudentIDLogic) bindStudentID(in *pb.SetStudentIDReq) (*pb.SetStudentIDResp, error) {
	uid, err := primitive.ObjectIDFromHex(in.UserId)
	if err != nil {
		return nil, err
	}
	result, err := l.svcCtx.UserInfoClient.UpdateStudentID(l.ctx, uid, in.StudentID)
	if err != nil {
		return nil, err
	}
	if result.MatchedCount == 0 {
		return nil, model.ErrNotFound
	}
	return &pb.SetStudentIDResp{
		Flag: true,
	}, nil
}

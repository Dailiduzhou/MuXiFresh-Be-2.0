package model

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/stores/mon"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
)

var _ UserAuthModel = (*customUserAuthModel)(nil)

type (
	// UserAuthModel is an interface to be customized, add more methods here,
	// and implement the added methods in customUserAuthModel.
	UserAuthModel interface {
		userAuthModel
		FindOneByEmail(ctx context.Context, email string) (*UserAuth, error)
		UpgradePassword(ctx context.Context, id primitive.ObjectID, old, hash string) (*mongo.UpdateResult, error)
		FindOneByUserId(ctx context.Context, userId primitive.ObjectID) (*UserAuth, error)
		UpdateByEmail(ctx context.Context, data *UserAuth) (*mongo.UpdateResult, error)
		UpdateByUserId(ctx context.Context, data *UserAuth) (*mongo.UpdateResult, error)
		UpdateEmailByUserIDIfMatch(ctx context.Context, uid primitive.ObjectID, expectedEmail, newEmail string) (*mongo.UpdateResult, error)
	}

	customUserAuthModel struct {
		*defaultUserAuthModel
	}
)

// NewUserAuthModel returns a model for the mongo.
func NewUserAuthModel(url, db, collection string) UserAuthModel {
	conn := mon.MustNewModel(url, db, collection)
	return &customUserAuthModel{
		defaultUserAuthModel: newDefaultUserAuthModel(conn),
	}
}

func (m *customUserAuthModel) UpdateByUserId(ctx context.Context, data *UserAuth) (*mongo.UpdateResult, error) {
	data.UpdateAt = time.Now()

	res, err := m.conn.UpdateOne(ctx, bson.M{"userInfoID": data.UserInfoID}, bson.M{"$set": data})

	return res, err
}

func (m *customUserAuthModel) FindOneByEmail(ctx context.Context, email string) (*UserAuth, error) {
	var data UserAuth

	err := m.conn.FindOne(ctx, &data, bson.M{"email": email})

	switch err {
	case nil:
		return &data, nil
	case mon.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customUserAuthModel) FindOneByUserId(ctx context.Context, userId primitive.ObjectID) (*UserAuth, error) {
	var data UserAuth

	err := m.conn.FindOne(ctx, &data, bson.M{"userInfoID": userId})

	switch err {
	case nil:
		return &data, nil
	case mon.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customUserAuthModel) UpdateByEmail(ctx context.Context, data *UserAuth) (*mongo.UpdateResult, error) {
	data.UpdateAt = time.Now()

	res, err := m.conn.UpdateOne(ctx, bson.M{"email": data.Email}, bson.M{"$set": data})

	return res, err
}

// 只回滚本次写入的邮箱。旧账号可能尚未绑定邮箱，此时要摘除字段以兼容 sparse 唯一索引。
func (m *customUserAuthModel) UpdateEmailByUserIDIfMatch(ctx context.Context, uid primitive.ObjectID, expectedEmail, newEmail string) (*mongo.UpdateResult, error) {
	fields := bson.M{"updateAt": time.Now()}
	update := bson.M{"$set": fields}
	if newEmail == "" {
		update["$unset"] = bson.M{"email": ""}
	} else {
		fields["email"] = newEmail
	}
	return m.conn.UpdateOne(ctx, bson.M{"userInfoID": uid, "email": expectedEmail}, update)
}

// 登录与改密并发时，只有仍使用原散列的账号可以升级。
func (m *customUserAuthModel) UpgradePassword(ctx context.Context, id primitive.ObjectID, old, hash string) (*mongo.UpdateResult, error) {
	return m.conn.UpdateOne(ctx, bson.M{"_id": id, "password": old}, bson.M{"$set": bson.M{"password": hash, "updateAt": time.Now()}})
}

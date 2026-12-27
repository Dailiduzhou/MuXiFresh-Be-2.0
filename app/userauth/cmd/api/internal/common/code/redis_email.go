package code

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

const (
	// 同一邮箱各用途共用配额。窗口从首次预占起计时，后续请求不延长窗口。
	// 集合只保存本窗口内的请求 ID，便于精确回补，最多 10 个成员。
	reserveEmailSendScript = `
local count = redis.call('scard', KEYS[2])
if redis.call('exists', KEYS[1]) == 1 or count >= 10 then
	return 0
end
redis.call('sadd', KEYS[2], ARGV[1])
if count == 0 then
	redis.call('expire', KEYS[2], 3600)
end
redis.call('setex', KEYS[1], 60, ARGV[1])
return 1`

	// 延迟到达的回补不能解除下一次发送的冷却，也不能扣减新窗口的用量。
	refundEmailSendScript = `
if redis.call('get', KEYS[1]) == ARGV[1] then
	redis.call('del', KEYS[1])
end
return redis.call('srem', KEYS[2], ARGV[1])`

	// 写入新码时同时清除旧的「已消费标记」：标记存在即代表这一代的码被用过，
	// 新一代码写入后旧标记必须失效。
	setEmailCodeScript = `
local prev = redis.call('get', KEYS[1]) or ''
local ttl = redis.call('pttl', KEYS[1])
local failures = redis.call('get', KEYS[3]) or '0'
redis.call('setex', KEYS[1], ARGV[2], ARGV[1])
redis.call('setex', KEYS[4], ARGV[2], ARGV[3])
redis.call('del', KEYS[2], KEYS[3])
return {prev, ttl, failures}`

	// 校验通过即消费：值相等才删除，并留下「已消费标记」记录该码的剩余有效期
	// （PTTL），供业务失败时按相同的剩余 TTL 恢复。标记的 TTL 即原始截止时间。
	consumeEmailCodeScript = `
local current = redis.call('get', KEYS[1])
if not current then return 0 end
local ttl = redis.call('pttl', KEYS[1])
if ARGV[1] ~= '' and current == ARGV[1] then
	redis.call('del', KEYS[1], KEYS[3], KEYS[4])
	if ttl > 0 then
		redis.call('psetex', KEYS[2], ttl, ARGV[1])
	else
		redis.call('del', KEYS[2])
	end
	return 1
end
if redis.call('incr', KEYS[3]) >= 5 then
	redis.call('del', KEYS[1], KEYS[3], KEYS[4])
else
	redis.call('pexpire', KEYS[3], ttl)
end
return 0`

	// 恢复本次消费掉的码：仅当「已消费标记」仍是本码、且当前没有更新的码时才写回，
	// 并把标记剩余的 TTL 原样应用给码，使其不晚于原始截止时间；剩余 TTL 已耗尽则
	// 视为失败，不复活过期码。
	restoreEmailCodeScript = `
if redis.call('get', KEYS[2]) == ARGV[1] then
	local ttl = redis.call('pttl', KEYS[2])
	if ttl <= 0 then
		redis.call('del', KEYS[2])
		return 0
	end
	if redis.call('exists', KEYS[1]) == 0 then
		redis.call('psetex', KEYS[1], ttl, ARGV[1])
		redis.call('del', KEYS[2])
		return 1
	end
end
return 0`

	// 用新码的 PTTL 计算覆盖后经过的毫秒，避免应用与 Redis 时钟偏差。
	// 写入标识避免并发重发时随机码恰好相同而误回滚。
	rollbackEmailCodeScript = `
if redis.call('get', KEYS[1]) ~= ARGV[1] then return 0 end
if ARGV[2] ~= '' and redis.call('get', KEYS[4]) ~= ARGV[2] then return 0 end
local elapsed = math.max(0, tonumber(ARGV[3]) - redis.call('pttl', KEYS[1]))
local remaining = tonumber(ARGV[5]) - elapsed
redis.call('del', KEYS[1], KEYS[3], KEYS[4])
if ARGV[4] ~= '' and remaining > 0 then
	redis.call('psetex', KEYS[1], remaining, ARGV[4])
	if tonumber(ARGV[6]) > 0 then
		redis.call('psetex', KEYS[3], remaining, ARGV[6])
	end
end
return 1`

	// 已消费标记的 key 前缀，放在码 key 命名空间之外，避免邮箱中含后缀时撞 key。
	usedCodeKeyPrefix = "used:"
)

func emailSendKeys(email string) []string {
	prefix := "fresh:email:{" + email + "}:"
	return []string{prefix + "cooldown", prefix + "window"}
}

func ReserveEmailSend(ctx context.Context, email, requestID string) (bool, error) {
	result, err := redisClient.EvalCtx(ctx, reserveEmailSendScript, emailSendKeys(email), requestID)
	return result == int64(1), err
}

func RefundEmailSend(ctx context.Context, email, requestID string) error {
	_, err := redisClient.EvalCtx(ctx, refundEmailSendScript, emailSendKeys(email), requestID)
	return err
}

func emailCodeTTL() int {
	return EmailCodeExpired * 60
}

func usedCodeKey(prefix string, key string) string {
	return usedCodeKeyPrefix + prefix + key
}

func emailCodeKeys(prefix, key string) []string {
	k := prefix + key
	return []string{k, usedCodeKey(prefix, key), "attempts:" + k, "generation:" + k}
}

type PreviousEmailCode struct {
	code, failures, generation string
	ttl, initialTTL            int64
}

func SetEmailCode(prefix, key, value string) error {
	_, err := SetEmailCodeWithPrevious(context.Background(), prefix, key, value)
	return err
}

func SetEmailCodeWithPrevious(ctx context.Context, prefix, key, value string) (PreviousEmailCode, error) {
	ttl := emailCodeTTL()
	prev := PreviousEmailCode{generation: uuid.NewString(), initialTTL: int64(ttl) * 1000, failures: "0"}
	result, err := redisClient.EvalCtx(ctx, setEmailCodeScript, emailCodeKeys(prefix, key), value, ttl, prev.generation)
	if err != nil {
		return prev, err
	}
	values, ok := result.([]interface{})
	if !ok || len(values) != 3 {
		return prev, errors.New("invalid email code snapshot")
	}
	old, codeOK := values[0].(string)
	ttlMS, ttlOK := values[1].(int64)
	failures, countOK := values[2].(string)
	if !codeOK || !ttlOK || !countOK {
		return prev, errors.New("invalid email code snapshot fields")
	}
	prev.code, prev.ttl, prev.failures = old, ttlMS, failures
	return prev, nil
}

func RollbackEmailCodeCtx(ctx context.Context, prefix, key, value string, prev PreviousEmailCode) error {
	_, err := redisClient.EvalCtx(ctx, rollbackEmailCodeScript, emailCodeKeys(prefix, key), value, prev.generation, prev.initialTTL, prev.code, prev.ttl, prev.failures)
	return err
}

// DelEmailCodeIfMatch removes the code only when it still equals value, so a
// rollback cannot delete a newer code written by a concurrent resend.
func DelEmailCodeIfMatch(prefix string, key string, value string) error {
	return DelEmailCodeIfMatchCtx(context.Background(), prefix, key, value)
}

func DelEmailCodeIfMatchCtx(ctx context.Context, prefix, key, value string) error {
	return RollbackEmailCodeCtx(ctx, prefix, key, value, PreviousEmailCode{})
}

// RestoreEmailCode re-inserts a consumed code after the follow-up business step
// failed, so the user can retry without requesting a new one. It writes only
// when this exact code was the most recently consumed one, no newer code exists,
// and the original deadline has not passed, so a superseded or expired code is
// never revived. The restored code keeps the original remaining lifetime.
func RestoreEmailCode(prefix string, key string, value string) error {
	_, err := redisClient.Eval(restoreEmailCodeScript,
		[]string{prefix + key, usedCodeKey(prefix, key)}, value)
	return err
}

func VerifyEmailCode(prefix string, key string, value string) bool {
	matched, err := redisClient.Eval(consumeEmailCodeScript, emailCodeKeys(prefix, key), value)
	if err != nil {
		return false
	}
	result, ok := matched.(int64)
	return ok && result == 1
}

package notification

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type redisQueueClient struct {
	client *redis.Client
}

func NewRedisQueueClient(addr, password string) RedisClient {
	return &redisQueueClient{client: redis.NewClient(&redis.Options{Addr: addr, Password: password})}
}

func (r *redisQueueClient) RPush(ctx context.Context, key string, values ...[]byte) error {
	args := make([]any, len(values))
	for i, value := range values {
		args[i] = value
	}
	return r.client.RPush(ctx, key, args...).Err()
}

func (r *redisQueueClient) LPop(ctx context.Context, key string) ([]byte, error) {
	return r.client.LPop(ctx, key).Bytes()
}

func (r *redisQueueClient) BLPop(ctx context.Context, timeout time.Duration, keys ...string) (string, []byte, error) {
	if timeout < time.Second {
		timeout = time.Second
	}
	result, err := r.client.BLPop(ctx, timeout, keys...).Result()
	if err != nil {
		return "", nil, err
	}
	return result[0], []byte(result[1]), nil
}

func (r *redisQueueClient) ZAdd(ctx context.Context, key string, score float64, member string) error {
	return r.client.ZAdd(ctx, key, redis.Z{Score: score, Member: member}).Err()
}

func (r *redisQueueClient) ZRangeByScoreWithScores(ctx context.Context, key string, min, max float64, offset, count int64) ([]ZMember, error) {
	rows, err := r.client.ZRangeByScoreWithScores(ctx, key, &redis.ZRangeBy{
		Min: strconv.FormatFloat(min, 'f', -1, 64), Max: strconv.FormatFloat(max, 'f', -1, 64),
		Offset: offset, Count: count,
	}).Result()
	if err != nil {
		return nil, err
	}
	result := make([]ZMember, 0, len(rows))
	for _, row := range rows {
		result = append(result, ZMember{Member: row.Member.(string), Score: row.Score})
	}
	return result, nil
}

func (r *redisQueueClient) ZRem(ctx context.Context, key string, members ...string) error {
	args := make([]any, len(members))
	for i, member := range members {
		args[i] = member
	}
	return r.client.ZRem(ctx, key, args...).Err()
}

func (r *redisQueueClient) HSet(ctx context.Context, key, field string, value []byte) error {
	return r.client.HSet(ctx, key, field, value).Err()
}

func (r *redisQueueClient) HGet(ctx context.Context, key, field string) ([]byte, error) {
	return r.client.HGet(ctx, key, field).Bytes()
}

func (r *redisQueueClient) HDel(ctx context.Context, key string, fields ...string) error {
	return r.client.HDel(ctx, key, fields...).Err()
}

func (r *redisQueueClient) LLen(ctx context.Context, key string) (int64, error) {
	return r.client.LLen(ctx, key).Result()
}

// Move scheduled tasks and expired claims back to the ready list atomically.
var promoteTasks = redis.NewScript(`
for _, key in ipairs({KEYS[1], KEYS[3]}) do
    for _, id in ipairs(redis.call('ZRANGEBYSCORE', key, '-inf', ARGV[1], 'LIMIT', 0, 50)) do
        redis.call('ZREM', key, id)
        if key == KEYS[1] then
            redis.call('ZREM', KEYS[3], id)
        end
        redis.call('RPUSH', KEYS[2], id)
    end
end
return 1
`)

func (r *redisQueueClient) promote(ctx context.Context, scheduled, queue string) error {
	return promoteTasks.Run(ctx, r.client, []string{scheduled, queue, queue + ":processing"}, time.Now().UnixNano()).Err()
}

var claimTask = redis.NewScript(`
local id = redis.call('LPOP', KEYS[1])
if id and redis.call('ZADD', KEYS[2], 'NX', ARGV[1], id) == 1 then
    return id
end
return nil
`)

func (r *redisQueueClient) claim(ctx context.Context, queue string) (string, error) {
	return claimTask.Run(ctx, r.client, []string{queue, queue + ":processing"}, time.Now().Add(2*time.Minute).UnixNano()).Text()
}

var acknowledgeRetryTask = redis.NewScript(`
if redis.call('ZSCORE', KEYS[2], ARGV[1]) then
    redis.call('ZREM', KEYS[1], ARGV[1])
end
return 1
`)

func (r *redisQueueClient) acknowledgeRetry(ctx context.Context, queue, scheduled, taskID string) error {
	return acknowledgeRetryTask.Run(ctx, r.client, []string{queue + ":processing", scheduled}, taskID).Err()
}

var retryDeadLetterTask = redis.NewScript(`
if redis.call('LREM', KEYS[1], 1, ARGV[1]) == 0 then
    return 0
end
redis.call('HSET', KEYS[3], ARGV[1], ARGV[2])
redis.call('RPUSH', KEYS[2], ARGV[1])
return 1
`)

func (r *redisQueueClient) retryTask(ctx context.Context, dlq, queue string, task *JobTask) error {
	payload, err := json.Marshal(task)
	if err != nil {
		return err
	}
	moved, err := retryDeadLetterTask.Run(ctx, r.client, []string{dlq, queue, "tasks"}, task.ID, payload).Int64()
	if err == nil && moved == 0 {
		return errors.New("task is no longer in the dead-letter queue")
	}
	return err
}

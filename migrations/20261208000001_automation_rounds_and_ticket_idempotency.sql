-- +goose Up
-- 自动化任务按轮次重入、固定代码版本、跳过结果；工单提交幂等键。
-- 启动时 AutoMigrate 先于本迁移执行并会补齐新列与新索引，但不会删除旧索引：
-- 旧唯一索引 (tenant_id, ticket_id, node_id) 必须删除，否则驳回后第二轮任务无法写入。
DROP PROCEDURE IF EXISTS UpgradeAutomationRoundsSafe;

-- +goose StatementBegin
CREATE PROCEDURE UpgradeAutomationRoundsSafe()
BEGIN
    DECLARE CONTINUE HANDLER FOR 1060 BEGIN END; -- 列已存在时忽略
    DECLARE CONTINUE HANDLER FOR 1061 BEGIN END; -- 索引已存在时忽略
    DECLARE CONTINUE HANDLER FOR 1091 BEGIN END; -- 索引或列不存在时忽略
    DECLARE CONTINUE HANDLER FOR 1146 BEGIN END; -- 表不存在时忽略

    -- 1. 自动化任务：执行轮次、固定代码版本、跳过/忽略失败时的结果
    ALTER TABLE `automation_tasks`
        ADD COLUMN `round` INT NOT NULL DEFAULT 1 COMMENT '节点执行轮次（驳回后重新进入节点时递增）';
    ALTER TABLE `automation_tasks`
        ADD COLUMN `codebook_version` BIGINT NOT NULL DEFAULT 0 COMMENT '首次执行固定的代码模板版本';
    ALTER TABLE `automation_tasks`
        ADD COLUMN `outcome` VARCHAR(16) NOT NULL DEFAULT '' COMMENT '跳过/忽略失败时写入流程的执行结果';

    -- 2. 唯一键加入轮次：先建新索引再删旧索引，避免中间窗口失去唯一约束
    ALTER TABLE `automation_tasks`
        ADD UNIQUE KEY `uk_tenant_ticket_node_round` (`tenant_id`, `ticket_id`, `node_id`, `round`);
    ALTER TABLE `automation_tasks` DROP INDEX `uk_tenant_ticket_node`;

    -- 3. 执行尝试：本次执行使用的代码模板版本
    ALTER TABLE `automation_task_attempts`
        ADD COLUMN `codebook_version` BIGINT NOT NULL DEFAULT 0 COMMENT '本次执行使用的代码模板版本';

    -- 4. 工单提交幂等键：NULL 不参与唯一约束，存量工单不受影响
    ALTER TABLE `ticket`
        ADD COLUMN `idempotency_key` VARCHAR(64) NULL DEFAULT NULL COMMENT '提单幂等键';
    ALTER TABLE `ticket`
        ADD UNIQUE KEY `uk_tenant_idempotency` (`tenant_id`, `idempotency_key`);
END;
-- +goose StatementEnd

CALL UpgradeAutomationRoundsSafe();
DROP PROCEDURE IF EXISTS UpgradeAutomationRoundsSafe;

-- +goose Down
DROP PROCEDURE IF EXISTS RollbackAutomationRoundsSafe;

-- +goose StatementBegin
CREATE PROCEDURE RollbackAutomationRoundsSafe()
BEGIN
    DECLARE CONTINUE HANDLER FOR 1060 BEGIN END;
    DECLARE CONTINUE HANDLER FOR 1061 BEGIN END;
    DECLARE CONTINUE HANDLER FOR 1091 BEGIN END;
    DECLARE CONTINUE HANDLER FOR 1146 BEGIN END;

    -- 回滚前只保留每个节点最新一轮，否则旧唯一索引无法重建
    DELETE t FROM `automation_tasks` t
        JOIN `automation_tasks` n
          ON n.tenant_id = t.tenant_id AND n.ticket_id = t.ticket_id AND n.node_id = t.node_id
         AND n.round > t.round;
    ALTER TABLE `automation_tasks`
        ADD UNIQUE KEY `uk_tenant_ticket_node` (`tenant_id`, `ticket_id`, `node_id`);
    ALTER TABLE `automation_tasks` DROP INDEX `uk_tenant_ticket_node_round`;
    ALTER TABLE `automation_tasks` DROP COLUMN `round`;
    ALTER TABLE `automation_tasks` DROP COLUMN `codebook_version`;
    ALTER TABLE `automation_tasks` DROP COLUMN `outcome`;
    ALTER TABLE `automation_task_attempts` DROP COLUMN `codebook_version`;
    ALTER TABLE `ticket` DROP INDEX `uk_tenant_idempotency`;
    ALTER TABLE `ticket` DROP COLUMN `idempotency_key`;
END;
-- +goose StatementEnd

CALL RollbackAutomationRoundsSafe();
DROP PROCEDURE IF EXISTS RollbackAutomationRoundsSafe;

import {
  DEFAULT_NUM_RETRIES,
  DEFAULT_RETRY_INTERVAL_SECONDS,
  DEFAULT_RETRY_TIMEOUT_SECONDS,
} from '@/features/orgs/projects/events/common/constants';
import { parseRequestTransform } from '@/features/orgs/projects/events/common/utils/parseRequestTransform';
import {
  ALL_TRIGGER_OPERATIONS,
  type BaseEventTriggerFormInitialData,
} from '@/features/orgs/projects/events/event-triggers/components/BaseEventTriggerForm/BaseEventTriggerFormTypes';
import type { EventTriggerViewModel } from '@/features/orgs/projects/events/event-triggers/types';
import { getSampleInputPayload } from '@/features/orgs/projects/events/event-triggers/utils/getSampleInputPayload';
import { isHeaderWithEnvValue } from '@/utils/hasura-api/guards';

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function parseEventTriggerFormInitialData(
  eventTrigger: EventTriggerViewModel,
): BaseEventTriggerFormInitialData {
  const webhook = eventTrigger.webhook_from_env
    ? `{{${eventTrigger.webhook_from_env}}}`
    : (eventTrigger.webhook ?? '');

  const { definition } = eventTrigger;
  const triggerOperations = ALL_TRIGGER_OPERATIONS.filter((op) => {
    switch (op) {
      case 'insert':
        return !!definition.insert;
      case 'update':
        return !!definition.update;
      case 'delete':
        return !!definition.delete;
      case 'manual':
        return !!definition.enable_manual;
      default:
        return false;
    }
  });
  const updateTriggerOn = Array.isArray(definition.update?.columns)
    ? 'choose'
    : 'all';
  const updateTriggerColumns =
    updateTriggerOn === 'choose'
      ? (definition.update?.columns as string[])
      : [];

  const headers: BaseEventTriggerFormInitialData['headers'] =
    eventTrigger.headers?.map((header) => {
      if (isHeaderWithEnvValue(header)) {
        return {
          name: header.name,
          type: 'fromEnv',
          value: header.value_from_env,
        };
      }
      return {
        name: header.name,
        type: 'fromValue',
        value: header.value,
      };
    }) ?? [];

  const { requestOptionsTransform, payloadTransform } = parseRequestTransform({
    requestTransform: eventTrigger.request_transform,
    sampleInput: getSampleInputPayload({}),
  });

  return {
    triggerName: eventTrigger.name,
    dataSource: eventTrigger.dataSource,
    tableName: eventTrigger.table.name,
    tableSchema: eventTrigger.table.schema,
    webhook,
    triggerOperations,
    updateTriggerOn,
    updateTriggerColumns,
    retryConf: {
      numRetries: eventTrigger.retry_conf.num_retries ?? DEFAULT_NUM_RETRIES,
      intervalSec:
        eventTrigger.retry_conf.interval_sec ?? DEFAULT_RETRY_INTERVAL_SECONDS,
      timeoutSec:
        eventTrigger.retry_conf.timeout_sec ?? DEFAULT_RETRY_TIMEOUT_SECONDS,
    },
    headers,
    sampleContext: [],
    ...(requestOptionsTransform ? { requestOptionsTransform } : {}),
    ...(payloadTransform ? { payloadTransform } : {}),
  };
}

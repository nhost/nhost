import {
  applyEventText,
  EVENT_TIME,
  exampleId,
  examplePayload,
  restoreEventText,
  utcTime,
} from '@/e2e/docs-screenshots/event-examples';

const event = {
  id: '85784c08-bc79-48d0-8d61-e2c55365bb16',
  scheduledTime: '2027-02-26T14:00:00.000Z',
  comment: 'Test notification',
};

const request = {
  id: event.id,
  comment: event.comment,
  created_at: '2027-02-26T13:59:50.123456Z',
  scheduled_time: event.scheduledTime,
  payload: { id: event.id, scheduled_time: event.scheduledTime },
};

describe('event screenshot examples', () => {
  it('only replaces generated fields on the event envelope', () => {
    const example = examplePayload(JSON.stringify(request), event.id, event);
    expect(JSON.parse(example)).toEqual({
      ...request,
      id: exampleId(1),
      created_at: '2026-01-01T11:59:59.000Z',
      scheduled_time: EVENT_TIME,
    });
  });

  it('keeps the manual event data and does not invent a schedule', () => {
    const manual = {
      id: event.id,
      created_at: request.created_at,
      event: request.payload,
    };
    const example = examplePayload(JSON.stringify(manual), event.id);
    expect(JSON.parse(example)).toEqual({
      ...manual,
      id: exampleId(1),
      created_at: EVENT_TIME,
    });
  });

  it.each([
    { id: exampleId(3) },
    { created_at: '2027-02-30T12:00:00Z' },
    { created_at: '2027-02-26T14:01:00Z' },
    { scheduled_time: request.created_at },
    { comment: 'Different event' },
  ])('rejects inconsistent webhook data: %o', (overrides) => {
    const payload = JSON.stringify({ ...request, ...overrides });
    expect(() => examplePayload(payload, event.id, event)).toThrow();
  });

  it('compares database timestamps at the precision displayed by the table', () => {
    expect(utcTime('2027-02-26T13:59:50.123456')).toBe(
      utcTime('2027-02-26T14:59:50.123+01:00'),
    );
  });
});

describe('temporary event text', () => {
  const root = document.createElement('div');

  beforeEach(() => {
    document.body.append(root);
  });

  afterEach(() => {
    root.remove();
    root.replaceChildren();
  });

  function field(original: string) {
    const node = document.createTextNode(original);
    root.append(node);
    return { node, original, example: exampleId(1), applied: false };
  }

  it('validates every target before changing the first one', () => {
    const first = field('first');
    const stale = field('old');
    stale.node.data = 'new';
    expect(() => applyEventText([first, stale])).toThrow();
    expect(() => applyEventText([first, first])).toThrow();
    expect(first.node.data).toBe('first');
    expect(stale.node.data).toBe('new');
  });

  it('restores only the selected text and never overwrites newer content', () => {
    const first = field('first');
    const updated = field('updated');
    const unrelated = field('first');
    applyEventText([first, updated]);
    expect(first.node.data).toBe(first.example);
    expect(unrelated.node.data).toBe('first');
    updated.node.data = 'new';
    restoreEventText([first, updated]);
    expect(first.node.data).toBe('first');
    expect(updated.node.data).toBe('new');
  });
});

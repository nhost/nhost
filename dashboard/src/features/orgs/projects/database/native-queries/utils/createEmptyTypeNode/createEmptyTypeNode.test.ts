import { createEmptyTypeNode } from './index';

describe('createEmptyTypeNode', () => {
  it('creates non-nullable empty scalar nodes', () => {
    expect(createEmptyTypeNode()).toEqual({
      kind: 'scalar',
      scalar: '',
      nullable: false,
    });
  });
});

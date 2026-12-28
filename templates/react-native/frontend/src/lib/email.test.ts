import { emailProblem } from '@/lib/email';

describe('emailProblem', () => {
  it('asks for an address when there is none', () => {
    expect(emailProblem('')).toBe('Enter your email address.');
    expect(emailProblem('   ')).toBe('Enter your email address.');
  });

  it('refuses what is not shaped like an address', () => {
    for (const typed of ['a', 'a@', '@b', 'a b@c.d', 'a@b c']) {
      expect(emailProblem(typed)).toBe('Enter a valid email address.');
    }
  });

  it('lets an address through, spaces around it included', () => {
    for (const typed of ['a@b', ' ada@example.com ', 'a.b+c@d.co.uk']) {
      expect(emailProblem(typed)).toBeUndefined();
    }
  });
});

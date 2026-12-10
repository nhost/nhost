import { buildSchema } from 'graphql';
import { render, screen, TestUserEvent, within } from '@/tests/testUtils';
import SchemaTypeGroups from './SchemaTypeGroups';

vi.mock('@graphiql/react', () => ({
  typeCategory: () => 'composite',
}));

vi.mock('@graphiql/plugin-doc-explorer', () => ({
  useDocExplorerActions: () => ({ push: vi.fn() }),
}));

const schema = buildSchema(`
  type users {
    id: Int
  }

  input users_bool_exp {
    id: Int
  }

  type Query {
    users(where: users_bool_exp): [users!]!
  }
`);

it('folds Other types with the button in its heading', async () => {
  const user = new TestUserEvent();
  render(<SchemaTypeGroups schema={schema} />);

  const toggle = within(
    screen.getByRole('heading', { name: /Other types/ }),
  ).getByRole('button', { expanded: false });

  expect(
    screen.queryByRole('button', { name: /users_bool_exp/ }),
  ).not.toBeInTheDocument();

  await user.click(toggle);

  expect(toggle).toHaveAttribute('aria-expanded', 'true');
  expect(
    screen.getByRole('button', { name: /users_bool_exp/ }),
  ).toBeInTheDocument();
});

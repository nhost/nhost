import { vi } from 'vitest';
import { mockMatchMediaValue } from '@/tests/mocks';
import {
  queryClient,
  render,
  screen,
  TestUserEvent,
  within,
} from '@/tests/testUtils';
import TemplateGallery from './TemplateGallery';
import { type ServiceTemplate, ServiceTemplates } from './templates';

const templates = Array.from(
  { length: 17 },
  (_, index): ServiceTemplate => ({
    ...ServiceTemplates[0],
    description: 'Sample service',
    slug: `service-${index + 1}`,
    name: `Example ${index + 1}`,
    image: `image-${index + 1}:latest`,
  }),
);

beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation(mockMatchMediaValue);
});

afterEach(() => {
  queryClient.clear();
  vi.clearAllMocks();
});

describe('Run template gallery', () => {
  it('shows four cards without filters and reserves the private-only badge for Valkey', async () => {
    const user = new TestUserEvent();
    render(<TemplateGallery templates={ServiceTemplates} />);
    const gallery = within(
      screen.getByRole('region', { name: 'Run templates' }),
    );
    expect(gallery.getAllByRole('button')).toHaveLength(4);
    for (const name of ['PgHero', 'Metabase', 'Meilisearch', 'Valkey']) {
      expect(
        gallery.getByRole('button', { name: new RegExp(name) }),
      ).toBeInTheDocument();
    }
    expect(gallery.queryByRole('searchbox')).not.toBeInTheDocument();
    const card = gallery.getByRole('button', { name: /Valkey/ });
    expect(card).toContainElement(gallery.getByText('Private only'));
    await user.click(card);
    expect(
      await screen.findByRole('dialog', { name: 'Valkey' }),
    ).toHaveAccessibleDescription(
      /Only services on this project’s private network can connect/,
    );
  });

  it('explains private and browser access to Meilisearch without exposing admin keys', async () => {
    const user = new TestUserEvent();
    render(<TemplateGallery templates={ServiceTemplates} onCreate={vi.fn()} />);
    await user.click(screen.getByRole('button', { name: /Meilisearch/ }));
    const setup = screen.getByRole('list', { name: 'Meilisearch setup' });
    expect(setup).toHaveTextContent('Keep master and admin keys on the server');
    expect(setup).toHaveTextContent('Private by default');
    expect(
      within(setup).getByRole('link', { name: 'Hasura Action' }),
    ).toHaveAttribute('href', 'https://docs.nhost.io/products/graphql/actions');
    await user.click(
      within(setup).getByRole('button', { name: 'Copy Meilisearch URL' }),
    );
    expect(await navigator.clipboard.readText()).toBe(
      'http://run-meilisearch:7700',
    );
    expect(setup).toHaveTextContent('Enable Publish on port 7700');
    expect(setup).toHaveTextContent('public HTTPS URL');
    expect(setup).toHaveTextContent(
      'search-only key restricted to an index containing only public data',
    );
    expect(setup).not.toHaveTextContent('localhost');
  });

  it('reveals more templates in batches and stops at the last result', async () => {
    const user = new TestUserEvent();
    render(<TemplateGallery templates={templates} />);
    const cards = () => screen.getAllByRole('button', { name: /Example/ });
    const more = screen.getByRole('button', { name: 'Show more templates' });
    expect(cards()).toHaveLength(8);
    await user.click(more);
    expect(cards()).toHaveLength(16);
    await user.click(more);
    expect(cards()).toHaveLength(17);
    expect(more).not.toBeInTheDocument();
  });

  it('searches beyond the visible cards and keeps the selected config in sync', async () => {
    const user = new TestUserEvent();
    render(<TemplateGallery templates={templates} />);
    const search = screen.getByRole('searchbox', { name: 'Search templates' });
    await user.type(search, ' IMAGE-17 ');
    expect(screen.getAllByRole('button', { name: /Example/ })).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: /Example 17/ }));
    const preview = within(
      await screen.findByRole('dialog', { name: 'Example 17' }),
    );
    expect(preview.getByText('image-17:latest')).toBeInTheDocument();
    expect(
      preview.getByRole('link', { name: 'Download service-17.toml' }),
    ).toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(search).toHaveValue(' IMAGE-17 ');
  });

  it('resets the batch when the search changes and lets users recover from no matches', async () => {
    const user = new TestUserEvent();
    render(<TemplateGallery templates={templates} />);
    await user.click(
      screen.getByRole('button', { name: 'Show more templates' }),
    );
    const search = screen.getByRole('searchbox', { name: 'Search templates' });
    await user.type(search, 'missing');
    expect(screen.getByText('No templates found.')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Clear search' }));
    expect(search).toHaveValue('');
    expect(search).toHaveFocus();
    expect(screen.getAllByRole('button', { name: /Example/ })).toHaveLength(8);
  });
});

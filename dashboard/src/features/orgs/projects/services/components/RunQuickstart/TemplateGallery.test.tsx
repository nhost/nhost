import { Globe } from 'lucide-react';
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
    category: index % 2 === 0 ? 'Web' : 'Data tools',
    icon: Globe,
    iconClassName: 'text-primary',
    description: 'Sample service',
    runtime: 'Example',
    verify: 'Open the service URL.',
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
  it('distinguishes private-only ports from services that can be published later', async () => {
    const user = new TestUserEvent();
    render(<TemplateGallery templates={ServiceTemplates} />);
    expect(screen.getAllByText('Private only')).toHaveLength(2);
    for (const name of ['Valkey', 'Memcached']) {
      const card = screen.getByRole('button', { name: new RegExp(name) });
      expect(card).toHaveTextContent('Private only');
      await user.click(card);
      expect(
        await screen.findByRole('dialog', { name }),
      ).toHaveAccessibleDescription(
        /Only services on this project’s private network can connect/,
      );
      await user.keyboard('{Escape}');
    }
    await user.click(screen.getByRole('button', { name: /Meilisearch/ }));
    expect(
      await screen.findByRole('dialog', { name: 'Meilisearch' }),
    ).not.toHaveAccessibleDescription(
      /Only services on this project’s private network can connect/,
    );
  });

  it('combines category filters and search, updating counts across the catalog', async () => {
    const user = new TestUserEvent();
    render(<TemplateGallery templates={ServiceTemplates} />);
    const caching = screen.getByLabelText('Caching');
    expect(caching).toHaveTextContent(/Caching\s*2/);
    await user.click(caching);
    expect(screen.getByRole('button', { name: /Valkey/ })).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /Memcached/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Meilisearch/ }),
    ).not.toBeInTheDocument();
    const data = screen.getByLabelText('Data tools');
    expect(data).toHaveTextContent(/Data tools\s*3/);
    await user.click(data);
    expect(screen.getByRole('button', { name: /PgHero/ })).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /Meilisearch/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: /Metabase/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Valkey/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /NGINX web server/ }),
    ).not.toBeInTheDocument();
    const search = screen.getByRole('searchbox', { name: 'Search templates' });
    await user.type(search, 'POSTGRES');
    expect(data).toHaveTextContent(/Data tools\s*1/);
    expect(screen.getByRole('button', { name: /PgHero/ })).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Metabase/ }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByLabelText('Web'));
    expect(screen.getByText('No templates found.')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Clear search' }));
    expect(
      screen.getByRole('button', { name: /NGINX web server/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /PgHero/ }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByLabelText('All'));
    expect(screen.getByRole('button', { name: /PgHero/ })).toBeInTheDocument();
  });

  it('resets the batch when changing categories', async () => {
    const user = new TestUserEvent();
    render(<TemplateGallery templates={templates} />);
    await user.click(
      screen.getByRole('button', { name: 'Show more templates' }),
    );
    await user.click(screen.getByLabelText('Web'));
    expect(screen.getAllByRole('button', { name: /Example/ })).toHaveLength(8);
    await user.click(
      screen.getByRole('button', { name: 'Show more templates' }),
    );
    expect(screen.getAllByRole('button', { name: /Example/ })).toHaveLength(9);
    expect(screen.getByText('Example 17')).toBeInTheDocument();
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

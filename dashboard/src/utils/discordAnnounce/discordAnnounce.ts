import { isPlatform } from '@/utils/env';
import { nhost } from '@/utils/nhost';
import { MAX_DISCORD_CONTENT_LENGTH } from './constants';

/**
 * This function sends content to the console logging channel through the
 * dashboard's API, which keeps the Discord webhook URL out of the browser.
 * @param content {string} This string to log on the particular channel.
 */
const discordAnnounce = async (content: string) => {
  if (!isPlatform()) {
    return;
  }

  const session = await nhost.refreshSession(60);

  if (!session) {
    return;
  }

  await fetch('/api/discord-announce', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${session.accessToken}`,
    },
    body: JSON.stringify({
      content: content.slice(0, MAX_DISCORD_CONTENT_LENGTH),
    }),
  });
};

export default discordAnnounce;

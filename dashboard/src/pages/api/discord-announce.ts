import { createAPIClient } from '@nhost/nhost-js/auth';
import { FetchError } from '@nhost/nhost-js/fetch';
import type { NextApiRequest, NextApiResponse } from 'next';
import { z } from 'zod';
import { createRateLimiter } from '@/utils/createRateLimiter';
import { MAX_DISCORD_CONTENT_LENGTH } from '@/utils/discordAnnounce/constants';
import { getAuthServiceUrl, isPlatform } from '@/utils/env';
import { isDevOrStaging } from '@/utils/helpers';

const REQUEST_TIMEOUT_MS = 5000;

const bodySchema = z.object({
  content: z.string().trim().min(1).max(MAX_DISCORD_CONTENT_LENGTH),
});

const isAllowed = createRateLimiter({ limit: 5, windowMs: 60_000 });

export const config = {
  api: {
    bodyParser: { sizeLimit: '16kb' },
  },
};

async function getUserId(authorization: string): Promise<string | null> {
  try {
    const { body } = await createAPIClient(getAuthServiceUrl()).getUser({
      headers: { Authorization: authorization },
      signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    });

    return body.id;
  } catch (error) {
    if (error instanceof FetchError && error.status < 500) {
      return null;
    }

    throw error;
  }
}

async function sendToDiscord(
  webhookUrl: string,
  userId: string,
  content: string,
) {
  // The content comes from the browser. A code block keeps Discord from
  // rendering its links and formatting, and the user ID shows who sent it.
  const quotedContent = content.replaceAll('`', "'");

  const response = await fetch(webhookUrl, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      username: isDevOrStaging() ? 'console-next(dev)' : 'console-next',
      content: `User ${userId}\n\`\`\`\n${quotedContent}\n\`\`\``,
      allowed_mentions: { parse: [] },
    }),
    signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
  });

  if (!response.ok) {
    throw new Error(`Discord responded with status ${response.status}`);
  }
}

export default async function handler(
  req: NextApiRequest,
  res: NextApiResponse,
) {
  if (req.method !== 'POST') {
    return res.setHeader('Allow', 'POST').status(405).end();
  }

  const webhookUrl = process.env.DISCORD_LOGGING_WEBHOOK_URL;

  if (!webhookUrl) {
    if (isPlatform()) {
      console.warn(
        'Discord announcement skipped: DISCORD_LOGGING_WEBHOOK_URL is not set',
      );
    }

    return res.status(204).end();
  }

  const { authorization } = req.headers;

  if (!authorization?.startsWith('Bearer ')) {
    return res.status(401).end();
  }

  const body = bodySchema.safeParse(req.body);

  if (!body.success) {
    return res.status(400).end();
  }

  try {
    const userId = await getUserId(authorization);

    if (!userId) {
      return res.status(401).end();
    }

    if (!isAllowed(userId)) {
      return res.status(429).end();
    }

    await sendToDiscord(webhookUrl, userId, body.data.content);

    return res.status(204).end();
  } catch (error) {
    // Only the message, as other properties could include the webhook URL. The
    // message includes it too when fetch cannot parse the URL.
    console.error(
      'Failed to announce on Discord:',
      error instanceof Error
        ? error.message.replaceAll(webhookUrl, '<redacted>')
        : 'unknown error',
    );

    return res.status(502).end();
  }
}

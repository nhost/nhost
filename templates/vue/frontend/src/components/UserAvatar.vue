<script setup lang="ts">
import { computed, shallowRef } from 'vue';
import type { AvatarWidth } from '@/app/account/avatar';
import { useAvatarSrc } from '@/app/account/useAvatarSrc';

/**
 * The account's picture over its initial, so the initial shows wherever the
 * picture does not paint.
 */
const props = defineProps<{
  avatarUrl: string | undefined;
  displayName: string;
  width: AvatarWidth;
}>();

const src = useAvatarSrc(
  () => props.avatarUrl,
  () => props.width,
);

// A picture that fails to load comes off, so the initial shows rather than a
// broken image. Kept per URL, so a new avatar gets its own try. Google's image
// host turns some requests away with a 403 or 429, more often ones that carry
// a Referer, so the image sends none.
const failed = shallowRef<string>();

// Falls back to a dot rather than an empty disc: a display name can be an
// empty string, and an account made by magic link often starts that way.
const initial = computed(
  () => props.displayName.trim().slice(0, 1).toUpperCase() || '·',
);
</script>

<template>
  <div
    aria-hidden="true"
    class="relative flex shrink-0 items-center justify-center overflow-hidden rounded-full bg-muted font-medium text-muted-foreground"
  >
    {{ initial }}
    <img
      v-if="src && src !== failed"
      :src="src"
      alt=""
      referrerpolicy="no-referrer"
      class="absolute inset-0 size-full object-cover"
      @error="failed = src"
    >
  </div>
</template>

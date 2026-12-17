import type { ReactNode } from 'react';
import {
  Pressable,
  type PressableProps,
  type StyleProp,
  StyleSheet,
  Text,
  type TextStyle,
  type ViewStyle,
} from 'react-native';
import { colors, fontSize, minTouch, radius } from '@/theme';

type Variant =
  | 'default'
  | 'destructive'
  | 'outline'
  | 'secondary'
  | 'ghost'
  | 'link';

// `default` is the full-width action of a form or sheet; `sm` is a secondary
// one, still tall enough to hit with a thumb.
type Size = 'default' | 'sm' | 'icon';

// Destructive is dark on red, unlike the React starter's white, which reads at
// 2.9:1 against `colors.destructive`; dark reads at 5.8:1.
const labelColor: Record<Variant, string> = {
  default: colors.primaryForeground,
  destructive: colors.primaryForeground,
  outline: colors.foreground,
  secondary: colors.foreground,
  ghost: colors.foreground,
  link: colors.primary,
};

/**
 * A button labelled `title`, after any icon passed as `children`. In a column
 * it stretches to the column's width.
 */
function Button({
  title,
  variant = 'default',
  size = 'default',
  disabled,
  style,
  labelStyle,
  children,
  ...props
}: Omit<PressableProps, 'children' | 'style'> & {
  title?: string;
  variant?: Variant;
  size?: Size;
  style?: StyleProp<ViewStyle>;
  labelStyle?: StyleProp<TextStyle>;
  children?: ReactNode;
}) {
  return (
    <Pressable
      role="button"
      disabled={disabled}
      style={({ pressed }) => [
        styles.base,
        variants[variant],
        sizes[size],
        pressed && styles.pressed,
        disabled && styles.disabled,
        style,
      ]}
      {...props}
    >
      {children}
      {title ? (
        <Text
          style={[
            styles.label,
            size === 'default' ? styles.labelDefault : styles.labelSmall,
            { color: labelColor[variant] },
            labelStyle,
          ]}
        >
          {title}
        </Text>
      ) : null}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  base: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
    borderRadius: radius.lg,
  },
  label: {
    fontWeight: '600',
    textAlign: 'center',
  },
  labelDefault: {
    fontSize: fontSize.body,
  },
  labelSmall: {
    fontSize: fontSize.subhead,
  },
  pressed: {
    opacity: 0.8,
  },
  disabled: {
    opacity: 0.5,
  },
});

const variants = StyleSheet.create({
  default: { backgroundColor: colors.primary },
  destructive: { backgroundColor: colors.destructive },
  outline: {
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: colors.input,
    backgroundColor: 'rgba(255, 255, 255, 0.05)',
  },
  secondary: { backgroundColor: colors.secondary },
  ghost: {},
  link: {},
});

const sizes = StyleSheet.create({
  default: { minHeight: 50, paddingHorizontal: 20, paddingVertical: 12 },
  sm: { minHeight: minTouch, paddingHorizontal: 16, gap: 6 },
  icon: { width: minTouch, height: minTouch },
});

export { Button };

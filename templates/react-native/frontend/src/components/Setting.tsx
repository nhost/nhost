import { type ReactNode, useState } from 'react';
import { StyleSheet, Text, View, type ViewProps } from 'react-native';
import Chevron from '@/components/Chevron';
import Dialog from '@/components/Dialog';
import ListRow from '@/components/ListRow';
import { useLargeText } from '@/lib/useLargeText';
import { colors, fontSize, inset, radius } from '@/theme';

/**
 * A grouped list of the account screen's settings, as a phone's settings app
 * draws one: a heading over it, a note under it, a line between its rows.
 * Every row draws the line above it, and the list hides the first one.
 */
export function SettingsSection({
  title,
  footer,
  children,
}: {
  title?: string;
  footer?: ReactNode;
  children: ReactNode;
}) {
  return (
    <View>
      {title ? (
        <Text role="heading" style={styles.heading}>
          {title}
        </Text>
      ) : null}
      <View style={styles.list}>
        <View style={styles.firstLineHidden}>{children}</View>
      </View>
      {footer ? <Text style={styles.footer}>{footer}</Text> : null}
    </View>
  );
}

/** One row of a `SettingsSection`. */
export function SettingsItem({ style, ...props }: ViewProps) {
  return <View style={[styles.item, style]} {...props} />;
}

/**
 * A row that opens a sheet with `children` in it. The row names the setting
 * and its value; `action` is what opening it does, which VoiceOver and
 * TalkBack read as the row's hint. A destructive row is just its label, in
 * red. `valueLabel` stands in for a `value` that is not text.
 */
export function DialogSetting({
  label,
  value,
  valueLabel,
  action,
  title,
  description,
  destructive = false,
  open: givenOpen,
  onOpenChange,
  onOpen,
  children,
}: {
  label: string;
  value: ReactNode;
  valueLabel?: string;
  action: string;
  title: string;
  description?: ReactNode;
  destructive?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Called as the row opens the sheet. */
  onOpen?: VoidFunction;
  children: ReactNode;
}) {
  const [ownOpen, setOwnOpen] = useState(false);
  const open = givenOpen ?? ownOpen;
  const setOpen = onOpenChange ?? setOwnOpen;
  const spoken = valueLabel ?? (typeof value === 'string' ? value : '');
  const largeText = useLargeText();

  return (
    <SettingsItem>
      <ListRow
        role="button"
        aria-label={spoken ? `${label}, ${spoken}` : label}
        accessibilityHint={action}
        onPress={() => {
          onOpen?.();
          setOpen(true);
        }}
      >
        <View style={[styles.text, largeText && styles.stacked]}>
          <Text style={[styles.label, destructive && styles.destructive]}>
            {label}
          </Text>
          {destructive ? null : (
            <Text
              style={[styles.value, largeText && styles.valueStacked]}
              numberOfLines={largeText ? undefined : 1}
            >
              {value}
            </Text>
          )}
        </View>
        {destructive ? null : <Chevron />}
      </ListRow>
      <Dialog
        open={open}
        onOpenChange={setOpen}
        title={title}
        description={description}
      >
        {children}
      </Dialog>
    </SettingsItem>
  );
}

const styles = StyleSheet.create({
  heading: {
    paddingHorizontal: inset.card,
    paddingBottom: 8,
    color: colors.mutedForeground,
    fontSize: fontSize.footnote,
    fontWeight: '600',
    letterSpacing: 0.5,
    textTransform: 'uppercase',
  },
  list: {
    overflow: 'hidden',
    borderRadius: radius.lg,
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: colors.border,
    backgroundColor: colors.card,
  },
  firstLineHidden: {
    marginTop: -StyleSheet.hairlineWidth,
  },
  item: {
    borderTopWidth: StyleSheet.hairlineWidth,
    borderTopColor: colors.border,
  },
  footer: {
    paddingHorizontal: inset.card,
    paddingTop: 8,
    color: colors.mutedForeground,
    fontSize: fontSize.footnote,
    lineHeight: 18,
  },
  text: {
    flex: 1,
    minWidth: 0,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  stacked: {
    flexDirection: 'column',
    alignItems: 'flex-start',
    gap: 2,
  },
  label: {
    color: colors.foreground,
    fontSize: fontSize.body,
  },
  value: {
    flex: 1,
    minWidth: 0,
    color: colors.mutedForeground,
    fontSize: fontSize.body,
    textAlign: 'right',
  },
  valueStacked: {
    flex: 0,
    textAlign: 'left',
  },
  destructive: {
    color: colors.destructive,
  },
});

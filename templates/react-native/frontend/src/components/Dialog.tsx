import { createContext, type ReactNode, use, useEffect, useRef } from 'react';
import {
  Animated,
  Easing,
  KeyboardAvoidingView,
  Modal,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { ToastStatus } from '@/components/Toast';
import { Button } from '@/components/ui/button';
import { colors, fontSize, inset, maxFontScale, radius } from '@/theme';

type Close = (then?: VoidFunction) => void;

const CloseDialog = createContext<Close>(() => undefined);

/**
 * Closes the dialog this renders inside, for a form that is done with it.
 * `then` runs once the dialog has gone.
 */
export function useCloseDialog(): Close {
  return use(CloseDialog);
}

// Mounted with the modal's content, so it rises on every opening. The
// backdrop fades in with the modal; the sheet slides up over it.
function Sheet({
  title,
  description,
  onClose,
  children,
}: {
  title: string;
  description?: ReactNode;
  onClose: VoidFunction;
  children: ReactNode;
}) {
  const { top, bottom } = useSafeAreaInsets();
  const rise = useRef(new Animated.Value(0)).current;

  useEffect(() => {
    Animated.timing(rise, {
      toValue: 1,
      duration: 260,
      easing: Easing.out(Easing.cubic),
      useNativeDriver: true,
    }).start();
  }, [rise]);

  // Android too: drawn edge to edge, the modal's window does not shrink for
  // the keyboard. The backdrop keeps a tall sheet under the status bar.
  //
  // No dimmed view spans the screen: iOS takes a screen-sized translucent
  // view for a dimming one and marks it modal, and React Native reuses the
  // view with that mark, which hides the next sheet from VoiceOver
  // (react-native#58361). The dim is the backdrop above the sheet and the
  // strip behind it instead.
  return (
    <KeyboardAvoidingView style={styles.foot} behavior="padding">
      <Pressable
        accessibilityLabel="Close"
        style={[styles.backdrop, { minHeight: top + 8 }]}
        onPress={onClose}
      />
      <View style={styles.behind}>
        <Animated.View
          role="dialog"
          aria-modal
          aria-label={title}
          style={[
            styles.sheet,
            { paddingBottom: bottom + 16 },
            {
              transform: [
                {
                  translateY: rise.interpolate({
                    inputRange: [0, 1],
                    outputRange: [480, 0],
                  }),
                },
              ],
            },
          ]}
        >
          <View aria-hidden style={styles.grabber} />
          {/* Scrolls when a small phone, or the keyboard, leaves less room
              than the sheet needs. */}
          <ScrollView
            style={styles.scroll}
            contentContainerStyle={styles.content}
            keyboardShouldPersistTaps="handled"
            bounces={false}
          >
            <View style={styles.header}>
              <Text
                role="heading"
                maxFontSizeMultiplier={maxFontScale.title3}
                style={styles.title}
              >
                {title}
              </Text>
              {description ? (
                <Text style={styles.description}>{description}</Text>
              ) : null}
            </View>
            {children}
          </ScrollView>
        </Animated.View>
      </View>
      <ToastStatus />
    </KeyboardAvoidingView>
  );
}

/**
 * A sheet that rises from the foot of the screen over the whole app, where a
 * thumb already is; a press on the backdrop closes it.
 */
export default function Dialog({
  open,
  onOpenChange,
  title,
  description,
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: ReactNode;
  children: ReactNode;
}) {
  const afterClose = useRef<VoidFunction | undefined>(undefined);

  // Only iOS says when a modal has gone; Android's goes at once.
  const close: Close = (then) => {
    onOpenChange(false);
    if (Platform.OS === 'ios') {
      afterClose.current = then;
    } else {
      then?.();
    }
  };

  const dismissed = (): void => {
    const then = afterClose.current;
    afterClose.current = undefined;
    then?.();
  };

  return (
    <Modal
      visible={open}
      transparent
      animationType="fade"
      statusBarTranslucent
      navigationBarTranslucent
      // Android's back button and gesture.
      onRequestClose={() => close()}
      onDismiss={dismissed}
    >
      <Sheet title={title} description={description} onClose={() => close()}>
        <CloseDialog value={close}>{children}</CloseDialog>
      </Sheet>
    </Modal>
  );
}

/**
 * The buttons at the foot of a sheet, full width, given with the one that acts
 * last and shown with it on top.
 */
export function DialogFooter({ children }: { children: ReactNode }) {
  return <View style={styles.footer}>{children}</View>;
}

/** Closes the dialog without doing anything else. */
export function DialogClose({
  disabled,
  title = 'Cancel',
}: {
  disabled?: boolean;
  title?: string;
}) {
  const close = useCloseDialog();

  return (
    <Button
      title={title}
      variant="secondary"
      disabled={disabled}
      onPress={() => close()}
    />
  );
}

const styles = StyleSheet.create({
  backdrop: {
    flex: 1,
    backgroundColor: 'rgba(0, 0, 0, 0.6)',
  },
  behind: {
    flexShrink: 1,
    backgroundColor: 'rgba(0, 0, 0, 0.6)',
  },
  foot: {
    flex: 1,
  },
  sheet: {
    width: '100%',
    maxWidth: 640,
    flexShrink: 1,
    alignSelf: 'center',
    gap: 12,
    paddingHorizontal: inset.screen,
    paddingTop: 8,
    borderTopLeftRadius: radius.xl,
    borderTopRightRadius: radius.xl,
    borderWidth: StyleSheet.hairlineWidth,
    borderBottomWidth: 0,
    borderColor: colors.border,
    backgroundColor: colors.card,
  },
  grabber: {
    alignSelf: 'center',
    width: 36,
    height: 5,
    borderRadius: 3,
    backgroundColor: colors.muted,
  },
  scroll: {
    flexShrink: 1,
  },
  content: {
    gap: 20,
  },
  header: {
    gap: 6,
  },
  title: {
    color: colors.foreground,
    fontSize: fontSize.title3,
    fontWeight: '600',
  },
  description: {
    color: colors.mutedForeground,
    fontSize: fontSize.subhead,
    lineHeight: 20,
  },
  footer: {
    flexDirection: 'column-reverse',
    gap: 12,
  },
});

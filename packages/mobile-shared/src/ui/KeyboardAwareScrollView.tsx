import { forwardRef, useState, type ReactNode } from 'react';
import { View, type ScrollView, type ScrollViewProps } from 'react-native';
import {
  KeyboardAwareScrollView as ControllerScrollView,
  KeyboardStickyView,
  type KeyboardAwareScrollViewRef,
} from 'react-native-keyboard-controller';

const FIELD_GAP = 24;

type Props = ScrollViewProps & {
  /** Pinned below the scroll, and rides on top of the keyboard. */
  footer?: ReactNode;
  /** Safe-area padding inside the footer, which the keyboard may cover. */
  footerInset?: number;
  /** Gap between the focused field and the keyboard. */
  bottomOffset?: number;
};

/** Use for ANY scrollable form: keeps the focused field visible above the keyboard. */
export const KeyboardAwareScrollView = forwardRef<React.ComponentRef<typeof ScrollView>, Props>(
  function KeyboardAwareScrollView({ footer, footerInset = 0, ...props }, ref) {
    const [footerHeight, setFooterHeight] = useState(0);
    const covered = footer ? Math.max(footerHeight - footerInset, 0) : 0;
    const scroll = (
      <ControllerScrollView
        ref={ref as React.Ref<KeyboardAwareScrollViewRef>}
        bottomOffset={covered + FIELD_GAP}
        extraKeyboardSpace={-footerInset}
        keyboardShouldPersistTaps="handled"
        keyboardDismissMode="interactive"
        {...props}
      />
    );
    if (!footer) return scroll;
    return (
      <>
        {scroll}
        <KeyboardStickyView offset={{ opened: footerInset }}>
          <View onLayout={(e) => setFooterHeight(e.nativeEvent.layout.height)}>{footer}</View>
        </KeyboardStickyView>
      </>
    );
  },
);

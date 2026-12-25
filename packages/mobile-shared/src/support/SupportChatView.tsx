// SupportChatView — the shared, themeable support-chat UI. It renders the
// intake form, the live message thread, the composer, and the closed/queue
// states from a UseSupportChat instance. Both mobile apps render it with
// their own palette so there is one chat UI, not two.
import { useMemo, useRef, useState, type ReactNode } from "react";
import {
  ActivityIndicator,
  FlatList,
  Platform,
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  View,
} from "react-native";
import { KeyboardAvoidingView } from 'react-native-keyboard-controller';
import { KeyboardAwareScrollView } from '../ui/KeyboardAwareScrollView';

import { SupportChatHistory } from "./SupportChatHistory";
import type { DisplayMessage, UseSupportChat } from "./useSupportChat";
import type { IntakeReason } from "./types";

export interface SupportPalette {
  background: string;
  surface: string;
  bubbleOwn: string;
  textOnOwn: string;
  text: string;
  textSecondary: string;
  border: string;
  primary: string;
  onPrimary: string;
  danger: string;
}

/** Context handed to onCreateTicket — everything a durable ticket needs. */
export interface SupportTicketContext {
  conversationId: string;
  caseId: string;
  subject: string;
  reason: string;
  transcript: string;
}

export interface SupportChatViewProps {
  chat: UseSupportChat;
  palette: SupportPalette;
  reasons: IntakeReason[];
  defaults?: { name?: string; email?: string };
  introTitle?: string;
  introSubtitle?: string;
  composerPlaceholder?: string;
  statusPlaceholder?: string;
  /** Returns true when the selected reason requires a date of birth. */
  requiresDob?: (reason: string) => boolean;
  /**
   * When set, a "Create a support ticket" action appears while the chat is
   * queued (waiting for an agent) and after it closes, so nobody is forced
   * to wait in line. The host app owns creation + navigation/toasts.
   */
  onCreateTicket?: (ctx: SupportTicketContext) => void;
}

export function SupportChatView({
  chat,
  palette,
  reasons,
  defaults,
  introTitle = "How can we help?",
  introSubtitle = "Start a conversation and we'll get back to you.",
  composerPlaceholder = "Type a message…",
  statusPlaceholder = "Briefly, what's going on?",
  requiresDob,
  onCreateTicket,
}: SupportChatViewProps) {
  const [composeNew, setComposeNew] = useState(false);

  const showIntake = composeNew || (!chat.conversation && chat.status !== "loading");

  if (chat.status === "loading" && !chat.conversation && !composeNew) {
    return (
      <View style={[styles.center, { backgroundColor: palette.background }]}>
        <ActivityIndicator color={palette.primary} />
      </View>
    );
  }

  if (showIntake) {
    return (
      <IntakeForm
        palette={palette}
        reasons={reasons}
        defaults={defaults}
        introTitle={introTitle}
        introSubtitle={introSubtitle}
        statusPlaceholder={statusPlaceholder}
        requiresDob={requiresDob}
        submitting={chat.status === "loading"}
        error={chat.error}
        history={
          <SupportChatHistory
            conversations={chat.history}
            palette={palette}
            loading={chat.historyLoading}
            onOpen={(c) => {
              setComposeNew(false);
              void chat.openConversation(c.id);
            }}
          />
        }
        onSubmit={async (input) => {
          await chat.startConversation(input);
          setComposeNew(false);
        }}
      />
    );
  }

  return (
    <ThreadView
      chat={chat}
      palette={palette}
      composerPlaceholder={composerPlaceholder}
      onNewChat={() => setComposeNew(true)}
      onCreateTicket={onCreateTicket}
    />
  );
}

// senderLabel renders a transcript line prefix for ticket descriptions.
function senderLabel(t: DisplayMessage["sender_type"]): string {
  if (t === "customer") return "Me";
  if (t === "staff") return "Support";
  if (t === "assistant") return "Assistant";
  return "System";
}

function ThreadView({
  chat,
  palette,
  composerPlaceholder,
  onNewChat,
  onCreateTicket,
}: {
  chat: UseSupportChat;
  palette: SupportPalette;
  composerPlaceholder: string;
  onNewChat: () => void;
  onCreateTicket?: (ctx: SupportTicketContext) => void;
}) {
  const [draft, setDraft] = useState("");
  const listRef = useRef<FlatList<DisplayMessage>>(null);
  const closed = chat.conversation?.status === "closed" || chat.status === "closed";

  const conv = chat.conversation;
  const ticketContext = (): SupportTicketContext => ({
    conversationId: conv?.id ?? "",
    caseId: conv?.case_id ?? "",
    subject: conv?.subject ?? "",
    reason: ((conv as Record<string, unknown> | null)?.intake as { reason?: string } | undefined)?.reason ?? "",
    transcript: chat.messages
      .filter((m) => !m.failed)
      .map((m) => `${senderLabel(m.sender_type)}: ${m.body}`)
      .join("\n"),
  });
  const queued = !closed && conv?.status === "pending";
  const offerTicket = Boolean(onCreateTicket && conv?.id);

  // Fire-and-forget: the durable outbox persists + retries the message, so
  // the composer can clear immediately and never block or lose the text.
  const send = () => {
    const body = draft.trim();
    if (!body) return;
    setDraft("");
    void chat.sendMessage(body);
  };

  // Offer a human once the bot has answered and nobody is queued yet, so
  // being unsatisfied is a one-tap path rather than something the customer
  // has to phrase correctly. The phrase below is what slm-router's
  // escalation pre-check matches on.
  const lastMessage = chat.messages[chat.messages.length - 1];
  const [handoffDismissed, setHandoffDismissed] = useState(false);
  const offerHuman =
    !closed &&
    !handoffDismissed &&
    conv?.status === "active" &&
    conv?.needs_human !== true &&
    lastMessage?.sender_type === "assistant";

  const requestHuman = () => {
    setHandoffDismissed(true);
    void chat.sendMessage("I'd like to talk to a human agent, please.");
  };

  return (
    <KeyboardAvoidingView
      style={[styles.flex, { backgroundColor: palette.background }]}
      behavior="padding"
      automaticOffset
    >
      <StatusBar chat={chat} palette={palette} />
      {queued && offerTicket ? (
        <View style={[styles.queueBanner, { borderBottomColor: palette.border, backgroundColor: palette.surface }]}>
          <Text style={[styles.queueBannerText, { color: palette.textSecondary }]}>
            Prefer not to wait?
          </Text>
          <Pressable
            onPress={() => onCreateTicket?.(ticketContext())}
            accessibilityRole="button"
            accessibilityLabel="Create a support ticket instead"
            hitSlop={6}
          >
            <Text style={[styles.link, styles.queueBannerLink, { color: palette.primary }]}>
              Create a support ticket
            </Text>
          </Pressable>
        </View>
      ) : null}
      {offerHuman ? (
        <View style={[styles.queueBanner, { borderBottomColor: palette.border, backgroundColor: palette.surface }]}>
          <Text style={[styles.queueBannerText, { color: palette.textSecondary }]}>
            Did that answer it?
          </Text>
          <View style={styles.handoffActions}>
            <Pressable
              onPress={() => setHandoffDismissed(true)}
              accessibilityRole="button"
              accessibilityLabel="Yes, that answered my question"
              hitSlop={6}
            >
              <Text style={[styles.queueBannerText, { color: palette.textSecondary }]}>Yes</Text>
            </Pressable>
            <Pressable
              onPress={requestHuman}
              accessibilityRole="button"
              accessibilityLabel="No, talk to a human agent"
              hitSlop={6}
            >
              <Text style={[styles.link, styles.queueBannerLink, { color: palette.primary }]}>
                Talk to a human
              </Text>
            </Pressable>
          </View>
        </View>
      ) : null}
      <FlatList
        ref={listRef}
        data={chat.messages}
        keyExtractor={(m) => m.id}
        renderItem={({ item }) => (
          <MessageBubble message={item} palette={palette} onRetry={chat.retryFailed} />
        )}
        contentContainerStyle={styles.listContent}
        onContentSizeChange={() => listRef.current?.scrollToEnd({ animated: true })}
        showsVerticalScrollIndicator={false}
      />
      {closed ? (
        <View style={[styles.closedBar, { borderTopColor: palette.border }]}>
          <Text style={[styles.closedText, { color: palette.textSecondary }]}>
            This conversation is closed.
          </Text>
          <Pressable onPress={onNewChat} accessibilityRole="button" accessibilityLabel="Start a new chat">
            <Text style={[styles.link, { color: palette.primary }]}>Start a new chat</Text>
          </Pressable>
          {offerTicket ? (
            <Pressable
              onPress={() => onCreateTicket?.(ticketContext())}
              accessibilityRole="button"
              accessibilityLabel="Create a support ticket from this conversation"
            >
              <Text style={[styles.link, { color: palette.primary }]}>Create a support ticket</Text>
            </Pressable>
          ) : null}
        </View>
      ) : (
        <View style={[styles.composer, { borderTopColor: palette.border, backgroundColor: palette.background }]}>
          <TextInput
            style={[styles.input, { backgroundColor: palette.surface, color: palette.text, borderColor: palette.border }]}
            placeholder={composerPlaceholder}
            placeholderTextColor={palette.textSecondary}
            value={draft}
            onChangeText={setDraft}
            multiline
            // Return sends instead of inserting a newline, and the field keeps
            // focus so a reply can be typed straight after.
            submitBehavior="submit"
            returnKeyType="send"
            onSubmitEditing={send}
            accessibilityLabel="Message"
          />
          <Pressable
            style={[styles.sendBtn, { backgroundColor: draft.trim() ? palette.primary : palette.border }]}
            onPress={send}
            disabled={!draft.trim()}
            accessibilityRole="button"
            accessibilityLabel="Send message"
          >
            <Text style={[styles.sendText, { color: palette.onPrimary }]}>Send</Text>
          </Pressable>
        </View>
      )}
    </KeyboardAvoidingView>
  );
}

function StatusBar({ chat, palette }: { chat: UseSupportChat; palette: SupportPalette }) {
  const conv = chat.conversation;
  const label = useMemo(() => {
    if (chat.status === "closed" || conv?.status === "closed") return "Closed";
    if (conv?.status === "pending") return chat.connected ? "Waiting for an agent…" : "Connecting…";
    if (conv?.status === "active") return chat.connected ? "Connected" : "Reconnecting…";
    return "";
  }, [chat.status, chat.connected, conv?.status]);

  if (!conv) return null;
  return (
    <View style={[styles.statusBar, { borderBottomColor: palette.border }]}>
      <View style={[styles.dot, { backgroundColor: chat.connected ? "#1f9d55" : palette.textSecondary }]} />
      <Text style={[styles.statusText, { color: palette.textSecondary }]}>
        {label}
        {conv.case_id ? `  ·  ${conv.case_id}` : ""}
      </Text>
    </View>
  );
}

function MessageBubble({
  message,
  palette,
  onRetry,
}: {
  message: DisplayMessage;
  palette: SupportPalette;
  onRetry: () => void;
}) {
  if (message.sender_type === "system") {
    return (
      <View style={styles.systemRow}>
        <Text style={[styles.systemText, { color: palette.textSecondary }]}>{message.body}</Text>
      </View>
    );
  }
  const own = message.sender_type === "customer";
  return (
    <View style={[styles.bubbleRow, own ? styles.rowEnd : styles.rowStart]}>
      <View
        style={[
          styles.bubble,
          own
            ? { backgroundColor: palette.bubbleOwn, opacity: message.pending && !message.failed ? 0.6 : 1 }
            : { backgroundColor: palette.surface, borderColor: palette.border, borderWidth: StyleSheet.hairlineWidth },
        ]}
      >
        {!own && message.sender_name ? (
          <Text style={[styles.senderName, { color: palette.textSecondary }]}>{message.sender_name}</Text>
        ) : null}
        <Text style={[styles.bubbleText, { color: own ? palette.textOnOwn : palette.text }]}>{message.body}</Text>
        {message.pending && !message.failed ? (
          <Text style={[styles.meta, { color: palette.textOnOwn }]}>Sending…</Text>
        ) : null}
        {message.failed ? (
          <Pressable onPress={onRetry} accessibilityRole="button" accessibilityLabel="Retry sending message">
            <Text style={[styles.meta, styles.failedMeta, { color: palette.danger }]}>Failed — tap to retry</Text>
          </Pressable>
        ) : null}
      </View>
    </View>
  );
}

function IntakeForm({
  palette,
  reasons,
  defaults,
  introTitle,
  introSubtitle,
  statusPlaceholder,
  requiresDob,
  submitting,
  error,
  history,
  onSubmit,
}: {
  palette: SupportPalette;
  reasons: IntakeReason[];
  defaults?: { name?: string; email?: string };
  introTitle: string;
  introSubtitle: string;
  statusPlaceholder: string;
  requiresDob?: (reason: string) => boolean;
  submitting: boolean;
  error: string | null;
  history?: ReactNode;
  onSubmit: (input: {
    message: string;
    reason: string;
    statusInfo: string;
    name?: string;
    email?: string;
    dob?: string;
  }) => Promise<void>;
}) {
  const [reason, setReason] = useState(reasons[0]?.value ?? "other");
  const [statusInfo, setStatusInfo] = useState("");
  const [message, setMessage] = useState("");
  const [dob, setDob] = useState("");

  const selected = reasons.find((r) => r.value === reason);
  const needsStatus = selected?.requiresStatus !== false;
  const needsDob = requiresDob?.(reason) ?? false;
  const canSubmit =
    message.trim().length > 0 && (!needsStatus || statusInfo.trim().length > 0) && (!needsDob || dob.trim().length > 0);

  return (
    <KeyboardAvoidingView
      style={[styles.flex, { backgroundColor: palette.background }]}
      behavior="padding"
    >
      <KeyboardAwareScrollView keyboardShouldPersistTaps="handled" showsVerticalScrollIndicator={false}>
        {history}
        <View style={styles.intake}>
            <Text style={[styles.introTitle, { color: palette.text }]}>{introTitle}</Text>
            <Text style={[styles.introSubtitle, { color: palette.textSecondary }]}>{introSubtitle}</Text>

            <Text style={[styles.label, { color: palette.text }]}>Topic</Text>
            <View style={styles.chips}>
              {reasons.map((r) => {
                const active = r.value === reason;
                return (
                  <Pressable
                    key={r.value}
                    onPress={() => setReason(r.value)}
                    style={[
                      styles.chip,
                      {
                        backgroundColor: active ? palette.primary : palette.surface,
                        borderColor: active ? palette.primary : palette.border,
                      },
                    ]}
                    accessibilityRole="button"
                    accessibilityState={{ selected: active }}
                    accessibilityLabel={r.label}
                  >
                    <Text style={{ color: active ? palette.onPrimary : palette.text, fontSize: 13 }}>{r.label}</Text>
                  </Pressable>
                );
              })}
            </View>

            {needsStatus ? (
              <>
                <Text style={[styles.label, { color: palette.text }]}>Summary</Text>
                <TextInput
                  style={[styles.field, { backgroundColor: palette.surface, color: palette.text, borderColor: palette.border }]}
                  placeholder={statusPlaceholder}
                  placeholderTextColor={palette.textSecondary}
                  value={statusInfo}
                  onChangeText={setStatusInfo}
                  accessibilityLabel="Summary"
                />
              </>
            ) : null}

            {needsDob ? (
              <>
                <Text style={[styles.label, { color: palette.text }]}>Date of birth (YYYY-MM-DD)</Text>
                <TextInput
                  style={[styles.field, { backgroundColor: palette.surface, color: palette.text, borderColor: palette.border }]}
                  placeholder="1990-01-01"
                  placeholderTextColor={palette.textSecondary}
                  value={dob}
                  onChangeText={setDob}
                  autoCapitalize="none"
                  accessibilityLabel="Date of birth"
                />
              </>
            ) : null}

            <Text style={[styles.label, { color: palette.text }]}>Message</Text>
            <TextInput
              style={[styles.fieldMultiline, { backgroundColor: palette.surface, color: palette.text, borderColor: palette.border }]}
              placeholder="Describe your issue…"
              placeholderTextColor={palette.textSecondary}
              value={message}
              onChangeText={setMessage}
              multiline
              accessibilityLabel="Message"
            />

            {error ? <Text style={[styles.error, { color: palette.danger }]}>{error}</Text> : null}

            <Pressable
              style={[styles.submit, { backgroundColor: canSubmit ? palette.primary : palette.border }]}
              disabled={!canSubmit || submitting}
              onPress={() => onSubmit({ message: message.trim(), reason, statusInfo: statusInfo.trim(), name: defaults?.name, email: defaults?.email, dob: dob.trim() || undefined })}
              accessibilityRole="button"
              accessibilityLabel="Start chat"
            >
              <Text style={[styles.submitText, { color: palette.onPrimary }]}>{submitting ? "Starting…" : "Start chat"}</Text>
            </Pressable>
        </View>
      </KeyboardAwareScrollView>
    </KeyboardAvoidingView>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  center: { flex: 1, alignItems: "center", justifyContent: "center" },
  listContent: { padding: 14, gap: 8 },
  statusBar: { flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 14, paddingVertical: 8, borderBottomWidth: StyleSheet.hairlineWidth },
  queueBanner: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", paddingHorizontal: 14, paddingVertical: 10, borderBottomWidth: StyleSheet.hairlineWidth },
  queueBannerText: { fontSize: 13 },
  queueBannerLink: { fontSize: 14 },
  handoffActions: { flexDirection: "row", alignItems: "center", gap: 18 },
  dot: { width: 8, height: 8, borderRadius: 4 },
  statusText: { fontSize: 12 },
  bubbleRow: { flexDirection: "row" },
  rowEnd: { justifyContent: "flex-end" },
  rowStart: { justifyContent: "flex-start" },
  bubble: { maxWidth: "82%", borderRadius: 14, paddingHorizontal: 12, paddingVertical: 8 },
  senderName: { fontSize: 11, marginBottom: 2, fontWeight: "600" },
  bubbleText: { fontSize: 15, lineHeight: 20 },
  meta: { fontSize: 11, marginTop: 3, opacity: 0.85 },
  failedMeta: { fontWeight: "600", opacity: 1 },
  systemRow: { alignItems: "center", paddingVertical: 4 },
  systemText: { fontSize: 12, fontStyle: "italic" },
  // Centre-aligned so the field and Send sit on one line however tall the
  // field grows; the input's own padding does the vertical centring of text.
  composer: { flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 10, paddingVertical: 8, borderTopWidth: StyleSheet.hairlineWidth },
  input: {
    flex: 1,
    minHeight: 40,
    maxHeight: 120,
    borderRadius: 20,
    borderWidth: StyleSheet.hairlineWidth,
    paddingHorizontal: 14,
    paddingTop: Platform.OS === "ios" ? 10 : 8,
    paddingBottom: Platform.OS === "ios" ? 10 : 8,
    fontSize: 15,
    lineHeight: 20,
  },
  sendBtn: { height: 40, minWidth: 64, paddingHorizontal: 16, borderRadius: 20, alignItems: "center", justifyContent: "center" },
  sendText: { fontSize: 15, fontWeight: "600" },
  closedBar: { padding: 16, borderTopWidth: StyleSheet.hairlineWidth, alignItems: "center", gap: 6 },
  closedText: { fontSize: 14 },
  link: { fontSize: 15, fontWeight: "600" },
  intake: { padding: 20, gap: 10 },
  introTitle: { fontSize: 22, fontWeight: "700" },
  introSubtitle: { fontSize: 14, lineHeight: 20, marginBottom: 6 },
  label: { fontSize: 13, fontWeight: "600", marginTop: 8 },
  chips: { flexDirection: "row", flexWrap: "wrap", gap: 8 },
  chip: { paddingHorizontal: 12, paddingVertical: 8, borderRadius: 16, borderWidth: StyleSheet.hairlineWidth },
  field: { height: 44, borderRadius: 10, borderWidth: StyleSheet.hairlineWidth, paddingHorizontal: 12, fontSize: 15 },
  fieldMultiline: { minHeight: 90, borderRadius: 10, borderWidth: StyleSheet.hairlineWidth, paddingHorizontal: 12, paddingTop: 10, fontSize: 15, textAlignVertical: "top" },
  error: { fontSize: 13, marginTop: 4 },
  submit: { height: 50, borderRadius: 10, alignItems: "center", justifyContent: "center", marginTop: 14 },
  submitText: { fontSize: 16, fontWeight: "700" },
});

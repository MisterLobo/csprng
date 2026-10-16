'use client';

import { useState, type FormEvent, type ReactNode } from 'react';
import styles from './ChatPanel.module.css';

export interface ChatMessage {
  id: string;
  sender: string;
  text: string;
  system?: boolean;
}

export type ChatTab = 'chat' | 'people';

export interface ChatPanelProps {
  messages: ChatMessage[];
  /** Backend-TBD shell: shows the unavailable note and disables send (I6). */
  unavailable?: boolean;
  onSend?: (text: string) => void;
  onClose?: () => void;
  /** Sidebar tabs (conference surface). */
  showTabs?: boolean;
  activeTab?: ChatTab;
  peopleCount?: number;
  onTabChange?: (tab: ChatTab) => void;
  peopleContent?: ReactNode;
}

const UNAVAILABLE_COPY = 'Chat history is unavailable in this build.';

export default function ChatPanel({
  messages,
  unavailable = false,
  onSend,
  onClose,
  showTabs = false,
  activeTab = 'chat',
  peopleCount = 0,
  onTabChange,
  peopleContent,
}: ChatPanelProps) {
  const [draft, setDraft] = useState('');

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    const text = draft.trim();
    if (text === '' || unavailable) return;
    onSend?.(text);
    setDraft('');
  };

  return (
    <section className={styles.panel} aria-label="Chat panel">
      <div className={styles.header}>
        {showTabs ? (
          <div role="tablist" aria-label="Sidebar" className={styles.tabs}>
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === 'chat'}
              aria-label="Chat"
              className={activeTab === 'chat' ? styles.tabActive : styles.tab}
              onClick={() => onTabChange?.('chat')}
            >
              Chat
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === 'people'}
              aria-label={`People, ${peopleCount} participants`}
              className={activeTab === 'people' ? styles.tabActive : styles.tab}
              onClick={() => onTabChange?.('people')}
            >
              People ({peopleCount})
            </button>
          </div>
        ) : (
          <h2 className={styles.heading}>Chat</h2>
        )}
        {onClose ? (
          <button
            type="button"
            className={styles.closeButton}
            aria-label="Close chat"
            onClick={onClose}
          >
            <span aria-hidden="true">✕</span>
          </button>
        ) : null}
      </div>

      {showTabs && activeTab === 'people' ? (
        <div className={styles.people}>{peopleContent}</div>
      ) : (
        <>
          {unavailable ? (
            <p className={styles.unavailable}>{UNAVAILABLE_COPY}</p>
          ) : null}
          <ol
            role="log"
            aria-live="polite"
            aria-label="Chat messages"
            className={styles.messageList}
          >
            {messages.map((m) =>
              m.system ? (
                <li key={m.id} className={styles.systemMessage}>
                  {m.sender} {m.text}
                </li>
              ) : (
                <li key={m.id} className={styles.message}>
                  <span className={styles.sender}>{m.sender}</span>
                  <span className={styles.text}>{m.text.slice(0, 140)}</span>
                </li>
              ),
            )}
          </ol>
          <form className={styles.composer} onSubmit={handleSubmit}>
            <label className={styles.visuallyHidden} htmlFor="chat-input">
              Chat message
            </label>
            <input
              id="chat-input"
              className={styles.input}
              type="text"
              value={draft}
              disabled={unavailable}
              placeholder={unavailable ? UNAVAILABLE_COPY : 'Message…'}
              onChange={(e) => setDraft(e.target.value)}
            />
            <button
              type="submit"
              className={styles.sendButton}
              aria-label="Send message"
              disabled={unavailable || draft.trim() === ''}
            >
              <span aria-hidden="true">➤</span>
            </button>
          </form>
        </>
      )}
    </section>
  );
}

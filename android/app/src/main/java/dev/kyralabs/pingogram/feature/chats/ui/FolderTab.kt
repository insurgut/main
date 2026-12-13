package dev.kyralabs.pingogram.feature.chats.ui

import androidx.compose.runtime.Immutable

private const val KEYWORD_ALERTS_FOLDER_ID = -1

/** A tab above the chat list. */
@Immutable
sealed interface FolderTab {
    /** Unmuted unread chats in the tab's list, for its badge; 0 shows none. */
    val unreadCount: Int

    /** Any chat of the tab's list is unread, muted ones included: its menu offers "Mark all as read". */
    val hasUnread: Boolean

    /** The folder the tab selects: null for "All chats", [KEYWORD_ALERTS_FOLDER_ID] for "Keyword alerts". */
    val folderId: Int?

    /** The main list. */
    data class AllChats(
        override val unreadCount: Int,
        override val hasUnread: Boolean = unreadCount > 0,
    ) : FolderTab {
        override val folderId: Int? get() = null
    }

    /**
     * "Keyword alerts" (board 30, owner decision 2026-11-15): the [chatCount] chats with a match of the user's keyword
     * alerts in the last week, last among the tabs while there are any and the user asked for the tab. No menu.
     */
    data class KeywordAlerts(
        val chatCount: Int,
    ) : FolderTab {
        override val unreadCount: Int get() = chatCount
        override val hasUnread: Boolean get() = false
        override val folderId: Int get() = KEYWORD_ALERTS_FOLDER_ID
    }

    /**
     * Chat folder [id], [title] as plain text (its custom emoji show as their fallback emoji), and TDLib's name of its
     * icon ([iconName], empty for none), which the tabs show where Appearance → Chat list → "Folder tabs" asks.
     */
    data class Folder(
        val id: Int,
        val title: String,
        override val unreadCount: Int,
        override val hasUnread: Boolean = unreadCount > 0,
        val iconName: String = "",
    ) : FolderTab {
        override val folderId: Int get() = id

        override fun toString() = "Folder(id=$id, unreadCount=$unreadCount, …)"
    }
}

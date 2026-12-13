package dev.kyralabs.pingogram.feature.chats.ui

import androidx.compose.runtime.staticCompositionLocalOf
import dev.kyralabs.pingogram.core.domain.repository.FolderTabStyle

internal data class FolderAppearance(
    val folderTabStyle: FolderTabStyle = FolderTabStyle.Text,
    val folderCounters: Boolean = true,
    val editFoldersButton: Boolean = true,
)

// The upstream tab composables only need these three settings from ChatSwipes.
internal val LocalChatSwipes = staticCompositionLocalOf { FolderAppearance() }

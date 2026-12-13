package dev.lisurgut.main3

import org.json.JSONArray
import org.json.JSONObject

internal data class MainFolder(
    val id: Int,
    val title: String = "",
    val icon: String = "Folder",
    val color: Int = -1,
    val includeAll: Boolean = true,
    val hideRead: Boolean = false,
    val hideArchived: Boolean = true,
    val included: List<Int> = emptyList(),
    val excluded: List<Int> = emptyList(),
    val pinned: List<Int> = emptyList(),
) {
    val valid get() = title.trim().let { it.codePointCount(0, it.length) in 1..12 } &&
        (includeAll || included.isNotEmpty() || pinned.isNotEmpty())

    fun chats(all: List<Conversation>): List<Conversation> {
        val pinOrder = pinned.withIndex().associate { it.value to it.index }
        return all.filter { chat ->
            val id = chat.profileId
            id in pinOrder || (
                id !in excluded && (includeAll || id in included) &&
                    (!hideRead || chat.unread > 0) && (!hideArchived || !chat.archived)
            )
        }.sortedWith(compareBy<Conversation> { pinOrder[it.profileId] ?: Int.MAX_VALUE }
            .thenByDescending { it.latest.time })
            .map { it.copy(pinned = it.profileId in pinOrder) }
    }

    fun encode(): JSONObject = JSONObject()
        .put("id", id).put("title", title.trim()).put("icon", icon).put("color", color)
        .put("include_all", includeAll).put("hide_read", hideRead).put("hide_archived", hideArchived)
        .put("included", JSONArray(included)).put("excluded", JSONArray(excluded)).put("pinned", JSONArray(pinned))

    companion object {
        fun read(data: JSONObject) = MainFolder(
            id = data.getInt("id"), title = data.getString("title"), icon = data.getString("icon"),
            color = data.optInt("color", -1), includeAll = data.optBoolean("include_all"),
            hideRead = data.optBoolean("hide_read"), hideArchived = data.optBoolean("hide_archived"),
            included = data.ids("included"), excluded = data.ids("excluded"), pinned = data.ids("pinned"),
        )
    }
}

internal data class MainFolders(
    val revision: Long = 0,
    val folders: List<MainFolder> = emptyList(),
    val allPosition: Int = 0,
    val style: String = "text",
    val counters: Boolean = true,
    val editButton: Boolean = true,
) {
    // ID zero represents the non-deletable All chats page.
    val order: List<Int> get() = folders.map { it.id }.toMutableList().apply { add(allPosition.coerceIn(0, size), 0) }

    fun save(folder: MainFolder): MainFolders =
        copy(folders = if (folders.any { it.id == folder.id }) folders.map { if (it.id == folder.id) folder else it }
            else folders + folder)

    fun remove(id: Int) = withOrder(order - id)
    fun reorder(ids: List<Int>): MainFolders =
        if (ids.size == order.size && ids.toSet() == order.toSet()) withOrder(ids) else this

    fun move(id: Int, delta: Int): MainFolders {
        val ids = order.toMutableList()
        val from = ids.indexOf(id)
        val to = from + delta
        if (from !in ids.indices || to !in ids.indices) return this
        ids.removeAt(from)
        ids.add(to, id)
        return withOrder(ids)
    }

    private fun withOrder(ids: List<Int>): MainFolders {
        val byId = folders.associateBy { it.id }
        return copy(folders = ids.mapNotNull(byId::get), allPosition = ids.indexOf(0))
    }

    fun encode(): JSONObject = JSONObject().put("revision", revision).put("all_position", allPosition)
        .put("tab_style", style).put("counters", counters).put("edit_button", editButton)
        .put("folders", JSONArray(folders.map { it.encode() }))

    companion object {
        fun read(data: JSONObject): MainFolders {
            val folders = data.getJSONArray("folders")
            return MainFolders(data.getLong("revision"), List(folders.length()) { MainFolder.read(folders.getJSONObject(it)) },
                data.optInt("all_position"), data.optString("tab_style", "text"),
                data.optBoolean("counters", true), data.optBoolean("edit_button", true))
        }
    }
}

private fun JSONObject.ids(key: String): List<Int> = optJSONArray(key)?.let { ids ->
    List(ids.length()) { ids.getInt(it) }
}.orEmpty()

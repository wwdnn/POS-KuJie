package com.thekujie.pos.application

import com.thekujie.pos.domain.AdminOffline
import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.GroupDraft
import com.thekujie.pos.domain.MasterRow
import com.thekujie.pos.domain.MenuAdminRules
import com.thekujie.pos.domain.MenuDraft
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.MenuFilter
import com.thekujie.pos.domain.MenuRules
import com.thekujie.pos.domain.OptionDraft
import com.thekujie.pos.domain.PickedPhoto
import com.thekujie.pos.domain.VersionConflict

/** Admin popup in front of the list; the drafts live in the controller so typing never rebuilds anything. */
enum class MenuScreen { NONE, MENU, LIBRARY, GROUP, GALLERY, CONFIRM }

data class MenuState(
    val catalog: Catalog = Catalog(emptyList(), emptyList(), emptyList()),
    val loaded: Boolean = false,
    val admin: Boolean = false,
    val filter: MenuFilter = MenuFilter.ACTIVE,
    val categoryId: String = "",
    val query: String = "",
    val page: Int = 0,
    val detail: String? = null,
    val pending: Map<String, Boolean> = emptyMap(),
    val message: String = "",
    val workGroups: List<MasterRow> = emptyList(),
    val screen: MenuScreen = MenuScreen.NONE,
    val tab: String = "info",
    val formError: String = "",
    val busy: Boolean = false,
    /** Bumped when a popup must redraw although nothing else in the state changed. */
    val rev: Int = 0,
    val confirm: MenuEntry? = null,
    val fromMenu: Boolean = false,
) {
    /** Admin list, or the groups the menus already use when the list could not be read, so a new menu can still pick one. */
    val workChoices get() = workGroups.ifEmpty { catalog.items.map { it.workGroupId }.filter { it.isNotEmpty() }.distinct().map { MasterRow(it, MenuRules.groupLabel(it), true, 0) } }
    val visible get() = MenuRules.visible(catalog.items, pending, filter, categoryId, query)
    val counts get() = MenuRules.counts(catalog.items, pending)
    val pages get() = maxOf(1, (visible.size + MenuRules.PAGE_SIZE - 1) / MenuRules.PAGE_SIZE)
    val shown get() = visible.drop(page.coerceAtMost(pages - 1) * MenuRules.PAGE_SIZE).take(MenuRules.PAGE_SIZE)
}

/** Menu page: cashiers flip Tersedia/Habis through the outbox, the card changes at once and says it is waiting. */
class MenuController(
    private val catalog: CatalogRepository,
    private val sync: SyncRepository,
    admin: Boolean,
    runner: (() -> Unit) -> Unit = { it() },
    private val menuAdmin: MenuAdminRepository? = null,
    private val ids: IdGenerator = IdGenerator { java.util.UUID.randomUUID().toString() },
) : Controller<MenuState>(MenuState(admin = admin), runner) {
    @Volatile var menuDraft: MenuDraft? = null
    @Volatile var groupDraft: GroupDraft? = null
    private val actionIds = HashMap<String, String>()

    fun load() = background {
        runCatching { sync.push() }
        // Admin sees inactive menus too; if that read fails (offline) the public list still shows.
        val admin = if (state.admin) menuAdmin?.let { runCatching { it.load() }.getOrNull() } else null
        // The full admin read failed (old server, offline): still try the pick list alone so the editor chips are not empty.
        val groups = admin?.workGroups ?: if (state.admin) menuAdmin?.let { runCatching { it.workGroups() }.getOrNull() } else null
        runCatching { admin?.catalog ?: catalog.catalog() }.onSuccess { loaded ->
            val waiting = runCatching { sync.pendingCount() }.getOrDefault(0) > 0
            update { s -> s.copy(catalog = loaded, workGroups = groups ?: s.workGroups, loaded = true, message = if (s.admin && admin == null && !s.loaded && menuAdmin != null) "Daftar menu lengkap belum termuat; menu nonaktif tidak tampil." else s.message, pending = if (waiting) s.pending.filter { (id, v) -> loaded.items.find { it.id == id }?.available != v } else emptyMap()) }
        }.onFailure { e -> update { it.copy(loaded = true, message = message(e, "Gagal memuat menu.")) } }
    }

    fun filter(value: MenuFilter) = update { it.copy(filter = value, page = 0) }
    fun category(id: String) = update { it.copy(categoryId = id, page = 0) }
    fun search(text: String) = update { it.copy(query = text, page = 0) }
    fun page(value: Int) = update { it.copy(page = value.coerceIn(0, it.pages - 1)) }
    fun detail(id: String?) = update { it.copy(detail = id) }
    fun clearMessage() = update { it.copy(message = "") }

    fun toggle(entry: MenuEntry) {
        if (!entry.active) return
        val next = !MenuRules.available(entry, state.pending)
        update { it.copy(pending = it.pending + (entry.id to next)) }
        background {
            if (!catalog.setAvailable(entry, next)) update { it.copy(message = "Tersimpan di perangkat, dikirim saat tersambung.") }
            load()
        }
    }

    // ---------- admin editors (mockup menuEditor / libraryDialog / drawGroupEditor)

    private fun open(screen: MenuScreen, tab: String = state.tab, fromMenu: Boolean = state.fromMenu) =
        update { it.copy(screen = screen, tab = tab, fromMenu = fromMenu, formError = "", rev = it.rev + 1) }

    fun newMenu() { if (!state.admin) return; menuDraft = MenuAdminRules.blankMenu(ids.next(), 0); update { it.copy(detail = null) }; open(MenuScreen.MENU, "info") }
    fun editMenu(entry: MenuEntry) { if (!state.admin) return; menuDraft = MenuAdminRules.menuOf(entry); update { it.copy(detail = null) }; open(MenuScreen.MENU, "info") }
    fun tab(value: String) = open(MenuScreen.MENU, value)
    fun gallery() = open(MenuScreen.GALLERY)
    fun backToMenu() = open(MenuScreen.MENU)
    fun library(fromMenu: Boolean) { if (state.admin) open(MenuScreen.LIBRARY, fromMenu = fromMenu) }
    fun newGroup() { groupDraft = MenuAdminRules.blankGroup(ids.next(), ids.next()); open(MenuScreen.GROUP) }
    fun editGroup(id: String) { groupDraft = state.catalog.groups.find { it.id == id }?.let(MenuAdminRules::groupOf) ?: return; open(MenuScreen.GROUP) }
    fun backToLibrary() = open(MenuScreen.LIBRARY)
    fun closeEditor() { menuDraft = null; groupDraft = null; update { it.copy(screen = MenuScreen.NONE, confirm = null, formError = "", rev = it.rev + 1) } }
    fun addOption() {
        val g = groupDraft ?: return
        if (g.options.size >= MenuAdminRules.MAX_OPTIONS) return update { it.copy(formError = "Satu grup maksimal ${MenuAdminRules.MAX_OPTIONS} pilihan.") }
        groupDraft = g.copy(options = g.options + OptionDraft(ids.next(), "", 0)); open(MenuScreen.GROUP)
    }
    fun usedBy(groupId: String) = state.catalog.items.count { groupId in it.optionGroupIds }

    fun askActive(entry: MenuEntry) { if (state.admin) update { it.copy(screen = MenuScreen.CONFIRM, confirm = entry, formError = "", rev = it.rev + 1) } }

    /** Runs [call] once per [key] while retrying with the same action id; the server replays the first answer. */
    private fun write(key: String, ok: String, fail: String, next: MenuScreen = MenuScreen.NONE, after: () -> Unit = {}, call: (String) -> Unit) {
        val repo = menuAdmin
        if (!state.admin || repo == null) return update { it.copy(formError = "Hanya admin dapat mengubah bagian ini.") }
        if (!claim({ it.busy }, { it.copy(busy = true, formError = "") })) return
        val actionId = synchronized(actionIds) { actionIds.getOrPut(key) { ids.next() } }
        background {
            runCatching { call(actionId) }.fold({
                synchronized(actionIds) { actionIds.remove(key) }
                after(); update { it.copy(busy = false, screen = next, confirm = null, message = ok, rev = it.rev + 1) }; load()
            }, { e ->
                if (e is VersionConflict) {
                    synchronized(actionIds) { actionIds.remove(key) }; after()
                    update { it.copy(busy = false, screen = next, confirm = null, message = "Data sudah berubah di perangkat lain. Data dimuat ulang, ulangi perubahan.", rev = it.rev + 1) }; load()
                } else update { it.copy(busy = false, formError = if (e is AdminOffline) "Hubungkan tablet sebelum menyimpan." else message(e, fail), rev = it.rev + 1) }
            })
        }
    }

    fun saveMenu(input: MenuDraft) {
        val draft = MenuAdminRules.withAutoOrder(input, state.catalog.items)
        menuDraft = draft
        MenuAdminRules.menuError(draft, state.catalog.items.filter { it.id != draft.id })?.let { return update { s -> s.copy(formError = it, rev = s.rev + 1) } }
        write("menu:${draft.id}", "Menu disimpan.", "Menu belum tersimpan.", after = { menuDraft = null }) { repo().saveMenu(it, draft) }
    }

    fun confirmActive() {
        val e = state.confirm ?: return
        write("active:${e.id}:${e.version}", "Status menu diperbarui.", "Status menu belum berubah.") { repo().setActive(it, e, !e.active) }
    }

    fun saveGroup(draft: GroupDraft) {
        groupDraft = draft
        MenuAdminRules.groupError(draft)?.let { return update { s -> s.copy(formError = it, rev = s.rev + 1) } }
        write("group:${draft.id}", "Grup pilihan disimpan.", "Grup belum tersimpan.", MenuScreen.LIBRARY, { groupDraft = null }) { repo().saveGroup(it, draft) }
    }

    /** Copy keeps every option, ids derived by the server; the copy opens in the editor so the rules can differ. */
    fun cloneGroup(id: String) {
        val source = state.catalog.groups.find { it.id == id } ?: return
        val newId = ids.next()
        write("copy:$id:${source.version}", "Grup disalin.", "Grup belum tersalin.", MenuScreen.LIBRARY) { repo().copyGroup(it, id, newId, source.name + " (salinan)") }
    }

    fun pickPhoto(photo: PickedPhoto) {
        MenuAdminRules.photoError(photo.mime, photo.bytes.size)?.let { return update { s -> s.copy(formError = it, rev = s.rev + 1) } }
        val draft = menuDraft ?: return
        if (!claim({ it.busy }, { it.copy(busy = true, formError = "") })) return
        background {
            runCatching { repo().upload(photo) }.fold({ up ->
                menuDraft = draft.copy(mediaId = up.mediaId, imageUrl = up.imageUrl)
                update { it.copy(busy = false, screen = MenuScreen.MENU, rev = it.rev + 1) }
            }, { e -> update { it.copy(busy = false, formError = if (e is AdminOffline) "Hubungkan tablet sebelum mengunggah." else message(e, "Foto belum terunggah."), rev = it.rev + 1) } })
        }
    }

    private fun repo() = checkNotNull(menuAdmin)
}

package tech.ordalie.orb.core

import androidx.compose.runtime.*
import androidx.compose.runtime.snapshots.SnapshotStateList
import kotlinx.coroutines.*
import org.json.*

// What `orb app` (mitosis/view) sends, as the app draws it; its Go types name each field.

data class Command(val name: String, val hint: String, val now: Boolean = false)
data class Ask(val id: String, val owner: String, val title: String, val message: String, val choices: List<String>, val free: Boolean)
/** A plugin's lines beside a conversation (the task list, a status, the last notice); alarm is an error. */
data class PluginSlot(val key: String, val lines: List<String>, val alarm: Boolean)
/** A plan window: percent left, when it resets (0 unknown) and how long it lasts (0 unknown, as "rolling"). */
data class Window(val name: String, val left: Double, val resets: Long, val span: Long = 0L)
/** What a conversation streamed over the last ten minutes: characters per second, one sample per ten
 *  seconds, oldest first, the newest ending at [at] on this device's clock. */
data class Trace(val at: Long, val cps: List<Int>)
data class Usage(val plan: String, val at: Long, val windows: List<Window>)
/** A message sent while a run was under way: a [steer] lands after the current step, else once the run ends. */
data class Queued(val text: String, val steer: Boolean)
/**
 * Something a conversation's turn runs: a tool ([verb] in the present, `running`, `editing`), a
 * subagent, a background job or a peer; [state] queued, running, waiting, completed or failed;
 * [started] when it began (Unix ms on this device's clock, 0 when unknown).
 */
data class LiveProc(
    val id: String,
    val kind: String,
    val verb: String,
    val target: String,
    val detail: String,
    val state: String,
    val started: Long = 0L,
)
/** A model a conversation can run on: [id] is "provider/id", [score] its Intelligence Index (0 unmeasured), [older] one listed only by a search or unfolded. */
data class Model(val id: String, val name: String, val score: Double = 0.0, val older: Boolean = false)
/** An open conversation; one with no id is Home's, what a new conversation will start on. */
data class Tab(
    val id: String = "", val title: String = "", val peer: String = "", val where: String = "", val remote: Boolean = false, val cwd: String = "", val busy: Boolean = false,
    val online: Boolean = true, val loaded: Boolean = true, val earlier: Boolean = false, val streaming: Boolean = false, val status: String = "", val model: String = "",
    val thinking: String = "", val levels: List<String> = emptyList(), val context: Double? = null, val tokens: Long = 0L, val contextWindow: Long = 0L, val cost: Double = 0.0, val usage: Usage? = null, val ask: Ask? = null,
    val unread: Int = 0, val commands: List<Command> = emptyList(), val models: List<Model> = emptyList(), val slots: List<PluginSlot> = emptyList(),
    val asleep: Boolean = false, val acting: Boolean = false, val processes: List<LiveProc> = emptyList(),
    /** While a run is under way, when it began (Unix ms, its Orb's clock); 0 when unknown. */
    val since: Long = 0L,
    val trace: Trace? = null,
    /** The run has answered, but its turn stays open on background work it started: it waits rather than works. */
    val waiting: Boolean = false,
    /** What was sent during the run and waits to land, oldest first; shown at the log's end, never among its rows. */
    val queued: List<Queued> = emptyList(),
) {
    val name: String get() = named(title)
    /** Its model as people say it, the short id when its name isn't known; "" with none. */
    val modelName: String get() = models.firstOrNull { it.id == model }?.name ?: model.substringAfter('/')
    /** What its page says before anything shows. */
    val empty: String get() = if (asleep) "asleep · a message wakes it" else if (loaded) "ready" else "loading…"
}
/** A conversation's title as every list shows it, capitalised as its titles plugin will. */
fun named(title: String) = title.ifEmpty { "new session" }.replaceFirstChar(Char::uppercaseChar)

data class Claim(val invitation: String, val claimant: String)
data class Invitation(val code: String, val expires: Long)
data class Prompt(val kind: String, val message: String, val placeholder: String, val options: List<Pair<String, String>>)
data class Login(val machine: String, val provider: String, val state: String, val url: String, val instructions: String, val code: String, val detail: String, val prompt: Prompt?)
data class State(
    val self: String = "", val up: Boolean = false, val tabs: List<Tab> = emptyList(), val claim: Claim? = null, val invitation: Invitation? = null,
    val joining: String = "", val launching: String = "", val login: Login? = null, val acting: Boolean = false, val summary: String = "starting",
    val latest: String = "", val commands: List<Command> = emptyList(),
)
/** An Orb running on a machine; `open` with `i:<instance>` shows it, loading it when the view had not. */
data class Running(val instance: String, val label: String, val busy: Boolean)
data class Folder(val cwd: String, val threads: Int, val modified: Long, val live: Boolean)
/**
 * A device. [plans] is each provider's plan windows there, as its conversations read them last;
 * [spend] what its conversations of the last 7 days cost, by provider (DESIGN.md, "Plan or spend").
 */
data class Machine(
    val id: String, val name: String, val self: Boolean, val connected: Boolean, val version: String, val launch: Boolean, val hue: Int, val running: List<Running>, val folders: List<Folder>,
    val plans: Map<String, Usage> = emptyMap(), val spend: Spend? = null,
)
/** What a device's conversations cost from [since] (read at [at], both Unix ms), in US dollars by provider. */
data class Spend(val since: Long, val at: Long, val providers: Map<String, Double>)
/**
 * A Home row: one conversation on some machine, in the one list ordered by latest activity. [state]
 * is asking, working, failed, done or idle; [since] (working only) when its run began and [detail]
 * its question, step, error or last answer's first line, each empty when the view does not know.
 * [tab] is its tab while the view keeps it loaded (empty, unloaded: `open` loads it again); [unread]
 * the answers that finished out of sight since it last showed, loaded or not; [from] the conversation
 * that started it when another agent did.
 */
data class Entry(
    val key: String, val title: String, val machine: String, val cwd: String, val modified: Long, val live: Boolean, val asks: Boolean, val tab: String,
    val unstored: Boolean, val deletable: Boolean,
    val where: String = "", val hue: Int = 0, val folder: String = "", val state: String = "idle", val since: Long = 0L, val detail: String = "", val unread: Int = 0,
    val from: Origin? = null,
)
/** Who started a conversation: [who] as lists name it (`mac · Better-orb`), [key] the starter's entry key when known. */
data class Origin(val key: String, val who: String)
/** Home: the machines, the conversations it lists (a month, and whatever is live or open), and how many [older] ones it holds back. */
data class Home(val machines: List<Machine> = emptyList(), val entries: List<Entry> = emptyList(), val older: Int = 0)
data class Span(val text: String, val bold: Boolean, val italic: Boolean, val code: Boolean, val strike: Boolean, val href: String)
/** A block of what Orb wrote, parsed by the view; an image carries its file path or web address in [src], its alt in [text]. */
data class Block(val type: String, val level: Int, val mark: String, val depth: Int, val spans: List<Span>, val lang: String, val text: String, val blocks: List<Block>, val rows: List<List<List<Span>>>, val src: String = "")
/** A step of a run; [ms] how long it ran, or a thought how long its answer took (null when not timed), [started] when a live one began here (0 unknown). */
data class Action(val key: String, val verb: String, val did: String, val target: String, val result: String, val live: Boolean, val failed: Boolean, val ms: Long? = null, val started: Long = 0L)
data class ExchangeChild(
    val agent: String,
    val prompt: String = "",
    val step: String = "",
    val state: String = "",
    val error: Boolean = false,
)
data class Exchange(
    val dir: String, val scope: String, val who: String, val peer: String, val session: String,
    val text: String, val status: String, val reply: String, val steps: String, val live: Boolean, val failed: Boolean,
    val children: List<ExchangeChild> = emptyList(),
)
/**
 * A line of a conversation. A run is one work group, the steps between two pieces of prose: [say]
 * the sentence the view words of its finished steps, [passed] and [failed] what its last test run
 * reported (failed: else the steps that failed), [open] whether a step failed, [ms] its finished
 * steps' total (0 when one was not timed), [now] the step running.
 */
data class Row(
    val key: String, val kind: String, val text: String, val via: String, val alarm: Boolean, val images: List<String>, val block: Block?,
    val exchange: Exchange?, val live: Boolean, val say: List<Span>, val now: String, val failed: Int, val actions: List<Action>,
    val entryId: String = "", val branch: Int = 0, val branches: List<String> = emptyList(),
    val passed: Int = 0, val open: Boolean = false, val ms: Long = 0L,
)
data class FsEntry(val name: String, val dir: Boolean, val size: Long, val modTime: Long, val git: String = "")
data class FsList(val path: String, val parent: String, val entries: List<FsEntry>)
data class FsFile(val path: String, val name: String, val size: Long, val modTime: Long, val binary: Boolean, val mime: String, val content: String)
data class FsMatch(val path: String, val rel: String, val name: String, val dir: Boolean, val size: Long, val modTime: Long)
data class Method(val auth: String, val label: String, val about: String, val account: Boolean)
data class Provider(val id: String, val name: String, val methods: List<Method>, val models: Int, val ready: Boolean, val holds: String, val status: String, val source: String)
data class Account(val provider: String, val providerName: String, val id: String, val name: String, val active: Boolean, val plan: String, val windows: List<Window>,
    /** `refused` or `limit` while Orb leaves it out, when it tries it again, and what its provider said. */
    val paused: String = "", val due: Long = 0, val refusal: String = "") {
    /** A refused login signs in again here; the machine's own is renewed where it was made. */
    val reconnects get() = paused == "refused" && id != "ambient"
    /** The windows worth drawing: the last ones read say nothing about a login that no longer works. */
    val drawn get() = if (paused == "refused") emptyList() else windows
}
data class Plugin(val name: String, val on: Boolean, val about: String, val choices: List<Choice>)
/** A plugin setting that takes one of a few values. */
data class Choice(val key: String, val values: List<String>, val value: String)
data class Completion(val text: String, val label: String, val detail: String)
data class MCPServer(
    val name: String,
    val transport: String,
    val target: String,
    val url: String,
    val command: String,
    val enabled: Boolean,
    val oauth: Boolean,
    val signedIn: Boolean,
    val synced: Boolean,
    val description: String,
)

private fun <T> JSONArray?.map(f: (JSONObject) -> T): List<T> = this?.let { a -> (0 until a.length()).mapNotNull { a.optJSONObject(it)?.let(f) } }.orEmpty()
private fun <T> JSONObject.list(name: String, f: (JSONObject) -> T): List<T> = optJSONArray(name).map(f)
fun JSONObject.strings(name: String): List<String> = optJSONArray(name)?.let { a -> (0 until a.length()).map(a::optString) }.orEmpty()
private fun JSONObject.obj(name: String) = optJSONObject(name)

private fun command(o: JSONObject) = Command(o.optString("name"), o.optString("hint"), o.optBoolean("now"))
private fun model(o: JSONObject) = Model(o.optString("id"), o.optString("name"), o.optDouble("score", 0.0), o.optBoolean("older"))
private fun window(o: JSONObject) = Window(o.optString("name"), o.optDouble("left"), o.optLong("resets"), o.optLong("span"))
private fun usage(o: JSONObject) = Usage(o.optString("plan"), o.optLong("at"), o.list("windows", ::window))
private fun <T> JSONObject?.byKey(f: (JSONObject, String) -> T?): Map<String, T> = this?.let { o -> o.keys().asSequence().mapNotNull { k -> f(o, k)?.let { k to it } }.toMap() }.orEmpty()
private fun trace(o: JSONObject) = Trace(o.optLong("at"), o.optJSONArray("cps")?.let { a -> (0 until a.length()).map { a.optInt(it) } }.orEmpty())
private fun liveProc(o: JSONObject) = LiveProc(
    o.optString("id"),
    o.optString("kind"),
    o.optString("verb"),
    o.optString("target"),
    o.optString("detail"),
    o.optString("state"),
    o.optLong("started"),
)
private fun tab(o: JSONObject) = Tab(
    o.optString("id"), o.optString("title"), o.optString("peer"), o.optString("where"), o.optBoolean("remote"), o.optString("cwd"), o.optBoolean("busy"), o.optBoolean("online"),
    o.optBoolean("loaded"), o.optBoolean("earlier"), o.optBoolean("streaming"), o.optString("status"), o.optString("model"), o.optString("thinking"), o.strings("levels"),
    o.optDouble("context", Double.NaN).takeUnless { it.isNaN() }, o.optLong("tokens"), o.optLong("context_window"), o.optDouble("cost", 0.0), o.obj("usage")?.let(::usage),
    o.obj("ask")?.let { Ask(it.optString("id"), it.optString("owner"), it.optString("title"), it.optString("message"), it.strings("choices"), it.optBoolean("free")) },
    o.optInt("unread"), o.list("commands", ::command), o.list("models", ::model),
    o.list("slots") { PluginSlot(it.optString("key"), it.strings("lines"), it.optBoolean("alarm")) }, o.optBoolean("asleep"), o.optBoolean("acting"),
    o.list("processes", ::liveProc), o.optLong("since"), o.obj("trace")?.let(::trace)?.takeIf { it.cps.isNotEmpty() }, o.optBoolean("waiting"),
    o.list("queued") { Queued(it.optString("text"), it.optBoolean("steer")) },
)
fun parseTab(o: JSONObject): Tab = tab(o)
fun parseHome(o: JSONObject): Home = home(o)
private fun state(o: JSONObject) = State(
    o.optString("self"), o.optBoolean("up"), o.list("tabs", ::tab), o.obj("claim")?.let { Claim(it.optString("invitation"), it.optString("claimant")) },
    o.obj("invitation")?.let { Invitation(it.optString("code"), it.optLong("expires")) }, o.optString("joining"), o.optString("launching"),
    o.obj("login")?.let { l ->
        Login(l.optString("machine"), l.optString("provider"), l.optString("state"), l.optString("url"), l.optString("instructions"), l.optString("code"), l.optString("detail"),
            l.obj("prompt")?.let { p -> Prompt(p.optString("kind"), p.optString("message"), p.optString("placeholder"), p.list("options") { it.optString("id") to it.optString("label") }) })
    },
    o.optBoolean("acting"), o.optString("summary"), o.optString("latest"), o.list("commands", ::command),
)
private fun entry(e: JSONObject) = Entry(
    e.optString("key"), e.optString("title"), e.optString("machine"), e.optString("cwd"), e.optLong("modified"), e.optBoolean("live"), e.optBoolean("asks"),
    e.optString("tab"), e.optBoolean("unstored"), e.optBoolean("deletable"),
    e.optString("where"), e.optInt("hue"), e.optString("folder"), e.optString("state").ifEmpty { "idle" }, e.optLong("since"), e.optString("detail"), e.optInt("unread"),
    e.optJSONObject("from")?.let { Origin(it.optString("key"), it.optString("who")) }?.takeIf { it.who.isNotEmpty() },
)
private fun home(o: JSONObject) = Home(
    o.list("machines") { m ->
        Machine(m.optString("id"), m.optString("name"), m.optBoolean("self"), m.optBoolean("connected"), m.optString("version"), m.optBoolean("launch"), m.optInt("hue"),
            m.list("running") { Running(it.optString("instance"), it.optString("label"), it.optBoolean("busy")) },
            m.list("folders") { Folder(it.optString("cwd"), it.optInt("threads"), it.optLong("modified"), it.optBoolean("live")) },
            m.obj("plans").byKey { o, k -> o.optJSONObject(k)?.let(::usage) },
            m.obj("spend")?.let { s -> Spend(s.optLong("since"), s.optLong("at"), s.obj("providers").byKey { o, k -> o.optDouble(k).takeUnless(Double::isNaN) }) })
    },
    o.list("entries", ::entry),
    o.optInt("older"),
)
private fun spans(a: JSONArray?) = a.map { Span(it.optString("t"), it.optBoolean("b"), it.optBoolean("i"), it.optBoolean("c"), it.optBoolean("s"), it.optString("h")) }
private fun block(o: JSONObject): Block = Block(
    o.optString("type"), o.optInt("level"), o.optString("mark"), o.optInt("depth"), spans(o.optJSONArray("spans")), o.optString("lang"), o.optString("text"),
    o.list("blocks", ::block), o.optJSONArray("rows")?.let { rows -> (0 until rows.length()).map { r -> rows.optJSONArray(r)?.let { cells -> (0 until cells.length()).map { spans(cells.optJSONArray(it)) } }.orEmpty() } }.orEmpty(),
    o.optString("src"),
)
private fun exchangeChild(o: JSONObject) = ExchangeChild(
    agent = o.optString("agent"),
    prompt = o.optString("prompt"),
    step = o.optString("step"),
    state = o.optString("state"),
    error = o.optBoolean("error"),
)
private fun exchange(o: JSONObject) = Exchange(
    o.optString("dir"), o.optString("scope"), o.optString("who"), o.optString("peer"), o.optString("session"),
    o.optString("text"), o.optString("status"), o.optString("reply"), o.optString("steps"), o.optBoolean("live"), o.optBoolean("failed"),
    o.list("children", ::exchangeChild),
)
private fun row(o: JSONObject) = Row(
    o.optString("k"), o.optString("kind"), o.optString("text"), o.optString("via"), o.optBoolean("alarm"), o.strings("images"), o.obj("block")?.let(::block),
    o.obj("exchange")?.let(::exchange), o.optBoolean("live"), spans(o.optJSONArray("say")), o.optString("now"), o.optInt("failed"),
    o.list("actions") { Action(it.optString("k"), it.optString("verb"), it.optString("did"), it.optString("target"), it.optString("result"), it.optBoolean("live"), it.optBoolean("failed"), if (it.has("ms") && !it.isNull("ms")) it.optLong("ms") else null, it.optLong("started")) },
    o.optString("entry_id"), o.optInt("branch"), o.strings("branches"), o.optInt("passed"), o.optBoolean("open"), o.optLong("ms"),
)
fun parseRow(o: JSONObject): Row = row(o)
fun parseFsList(r: Reply): FsList? = r.obj?.let { o ->
    FsList(
        path = o.optString("path"),
        parent = o.optString("parent"),
        entries = o.list("entries") { e ->
            FsEntry(
                name = e.optString("name"),
                dir = e.optBoolean("dir"),
                size = e.optLong("size"),
                modTime = e.optLong("mod_time"),
                git = e.optString("git"),
            )
        },
    )
}
fun parseFsFile(r: Reply): FsFile? = r.obj?.let { o ->
    FsFile(
        path = o.optString("path"),
        name = o.optString("name"),
        size = o.optLong("size"),
        modTime = o.optLong("mod_time"),
        binary = o.optBoolean("binary"),
        mime = o.optString("mime"),
        content = o.optString("content"),
    )
}
fun parseFsFind(r: Reply): List<FsMatch> = r.obj?.list("matches") { m ->
    FsMatch(
        path = m.optString("path"),
        rel = m.optString("rel"),
        name = m.optString("name"),
        dir = m.optBoolean("dir"),
        size = m.optLong("size"),
        modTime = m.optLong("mod_time"),
    )
}.orEmpty()

fun providers(a: JSONArray?) = a.map { p ->
    Provider(p.optString("id"), p.optString("name"), p.list("methods") { Method(it.optString("auth"), it.optString("label"), it.optString("about"), it.optBoolean("account")) },
        p.optInt("models"), p.optBoolean("ready"), p.optString("holds"), p.optString("status"), p.optString("source"))
}
fun accounts(a: JSONArray?) = a.map { Account(it.optString("provider"), it.optString("provider_name"), it.optString("id"), it.optString("name"), it.optBoolean("active"), it.optString("plan"), it.list("windows", ::window), it.optString("paused"), it.optLong("due"), it.optString("refusal")) }
fun plugins(a: JSONArray?) = a.map { Plugin(it.optString("name"), it.optBoolean("on"), it.optString("about"), it.list("choices") { c -> Choice(c.optString("key"), c.strings("values"), c.optString("value")) }) }
fun completions(a: JSONArray?) = a.map { Completion(it.optString("text"), it.optString("label"), it.optString("detail")) }
fun parseMCPServers(r: Reply): Pair<List<MCPServer>, List<String>> {
    val o = r.obj ?: return emptyList<MCPServer>() to emptyList()
    val servers = o.list("servers") { s ->
        MCPServer(
            name = s.optString("name"),
            transport = s.optString("transport"),
            target = s.optString("target"),
            url = s.optString("url"),
            command = s.optString("command"),
            enabled = s.optBoolean("enabled"),
            oauth = s.optBoolean("oauth"),
            signedIn = s.optBoolean("signed_in"),
            synced = s.optBoolean("synced"),
            description = s.optString("description"),
        )
    }
    return servers to o.strings("errors")
}

/** A reply to an intent: its result, or the words of why it failed. */
class Reply(val result: Any?, val error: String?) {
    val obj get() = result as? JSONObject
    val array get() = result as? JSONArray
}

/**
 * The app's side of `orb app`, the view every Orb app draws (mitosis/view): what it shows, kept as
 * the view sends it, and the intents it sends back. Everything the app does with Orb goes here.
 */
class View(private val scope: CoroutineScope, orb: Orb, private val budget: Int, private val alert: (tab: String, title: String, text: String) -> Unit) {
    var state by mutableStateOf(State())
        private set
    var home by mutableStateOf(Home())
        private set
    /** Each followed conversation's rows, as the view last patched them. */
    val rows = mutableStateMapOf<String, SnapshotStateList<Row>>()
    private var visible = false
    private var shown = emptyList<String>()

    // A view started again (its process died) hears what this side shows, and sends everything again.
    private val lines = orb.lines(scope, "orb-app", "app", "--name", "this phone", heard = ::heard) {
        send("hello", "budget" to budget); send("visible", "on" to visible); send("show", "tabs" to JSONArray(shown))
    }

    init { send("hello", "budget" to budget) }

    private fun heard(o: JSONObject) {
        scope.launch(Dispatchers.Main) {
            when (o.optString("t")) {
                "state" -> {
                    state = state(o)
                    rows.keys.retainAll(state.tabs.map(Tab::id).toSet())
                }
                "home" -> home = home(o)
                "rows" -> rows.getOrPut(o.optString("tab")) { mutableStateListOf() }.apply {
                    val at = o.optInt("at").coerceAtMost(size)
                    subList(at, size).clear()
                    addAll(o.optJSONArray("rows").map(::row))
                }
                "alert" -> alert(o.optString("tab"), o.optString("title"), o.optString("text"))
            }
        }
    }

    private fun intent(name: String, args: Array<out Pair<String, Any?>>) = JSONObject().put("do", name).apply { args.forEach { (k, v) -> put(k, v ?: JSONObject.NULL) } }

    /** Asks the view something it does at once or on its own time; nothing comes back. */
    fun send(name: String, vararg args: Pair<String, Any?>) {
        scope.launch(Dispatchers.IO) { lines.send(intent(name, args)) }
    }

    /** Asks the view something and waits for its reply (a join waits for the computer's yes, up to its code's ten minutes). */
    suspend fun ask(name: String, vararg args: Pair<String, Any?>, timeoutMs: Long = 120_000): Reply {
        val r = lines.call(intent(name, args), timeoutMs)
        return Reply(r.opt("result").takeUnless { it == JSONObject.NULL }, r.optJSONObject("error")?.optString("message") ?: r.optString("error").ifEmpty { null })
    }

    /** What a new conversation on each machine starts on, as it last said: a tab with no id, its
     *  models, the default and the default's reasoning. */
    val defaults = mutableStateMapOf<String, Tab>()

    suspend fun readDefault(peer: String) {
        ask("models", "machine" to peer).obj?.let { o ->
            defaults[peer] = Tab(peer = peer, where = if (peer == state.self) "phone" else machine(peer)?.name.orEmpty(), model = o.optString("default"),
                thinking = o.optString("thinking"), levels = o.strings("levels"), models = o.list("models", ::model))
        }
    }

    /** Makes a model, at a reasoning level ("" keeps the level), the default for new conversations on a machine. */
    suspend fun makeDefault(peer: String, model: String, level: String = "") {
        defaults[peer]?.let { defaults[peer] = it.copy(model = model, thinking = level.ifEmpty { it.thinking }) }
        ask("default", "machine" to peer, "name" to model, "level" to level)
        readDefault(peer)
    }

    fun visible(on: Boolean) { visible = on; send("visible", "on" to on) }
    fun show(tabs: List<String>) { if (tabs != shown) { shown = tabs; send("show", "tabs" to JSONArray(tabs)) } }
    fun tab(id: String?) = state.tabs.firstOrNull { it.id == id }
    /** A conversation's state in a word, as the desktop's sidebar says it; empty awake and at rest. Its
     *  Orb unreachable, it is asleep (a message wakes it), waking, or, on a peer, offline. */
    fun word(t: Tab) = when {
        t.ask != null -> "asks"
        t.busy -> "working"
        t.asleep -> "asleep"
        !t.online -> if (t.remote) "offline" else "waking…"
        rows[t.id]?.lastOrNull()?.let { it.kind == "note" && it.text == "stopped" } == true -> "stopped"
        else -> ""
    }
    fun machine(id: String) = home.machines.firstOrNull { it.id == id }
    /** The hue a machine's sessions are told apart by: 0 for this phone's default, 1 to 8 for a pinned or peer color. */
    fun hue(peer: String?): Int {
        if (peer == null) return 0
        val h = machine(peer)?.hue ?: 0
        return if (peer == state.self) h else h.coerceAtLeast(1)
    }

    /** Pins a machine's channel hue (1..8) or resets to auto (0). */
    fun setHue(machine: String, hue: Int) = send("hue", "machine" to machine, "hue" to hue)

    /** Up to 50 conversations, among all of them (Home's held-back ones too), that match [text]. */
    suspend fun search(text: String): List<Entry> = ask("search", "text" to text).array.map(::entry)

    /** Archives or unarchives a thread by key. */
    fun archive(key: String, archived: Boolean = true, onDone: (String?) -> Unit = {}) {
        scope.launch(Dispatchers.IO) {
            val r = ask("archive", "key" to key, "archived" to archived)
            withContext(Dispatchers.Main) { onDone(r.error) }
        }
    }

    /** Loads archived threads, optionally filtered to a machine. */
    fun archivedThreads(machine: String = "", onDone: (List<Entry>, String?) -> Unit) {
        scope.launch(Dispatchers.IO) {
            val r = if (machine.isEmpty()) ask("threads.archived") else ask("threads.archived", "machine" to machine)
            val entries = r.obj?.list("entries", ::entry) ?: r.array.map(::entry)
            withContext(Dispatchers.Main) { onDone(entries, r.error) }
        }
    }

    /** Stops this machine's Mitosis: it starts again with the current environment (the Linux). */
    fun restart() = send("restart")

    /** Lists MCP servers configured on a machine. */
    fun mcpList(machine: String = "", onDone: (List<MCPServer>, List<String>, String?) -> Unit) {
        scope.launch(Dispatchers.IO) {
            val r = ask("mcp", "machine" to machine)
            val (servers, errors) = parseMCPServers(r)
            withContext(Dispatchers.Main) { onDone(servers, errors, r.error) }
        }
    }

    /** Adds an MCP server (remote HTTP URL or local stdio command) on a machine. */
    fun mcpAdd(
        machine: String = "",
        name: String,
        url: String = "",
        command: String = "",
        args: List<String> = emptyList(),
        token: String = "",
        onDone: (String?) -> Unit = {},
    ) {
        scope.launch(Dispatchers.IO) {
            val r = ask(
                "mcp.add",
                "machine" to machine,
                "name" to name,
                "url" to url,
                "command" to command,
                "args" to JSONArray(args),
                "token" to token,
            )
            withContext(Dispatchers.Main) { onDone(r.error) }
        }
    }

    /** Enables or disables an MCP server on a machine. */
    fun mcpToggle(machine: String = "", name: String, enabled: Boolean, onDone: (String?) -> Unit = {}) {
        scope.launch(Dispatchers.IO) {
            val r = ask("mcp.toggle", "machine" to machine, "name" to name, "on" to enabled)
            withContext(Dispatchers.Main) { onDone(r.error) }
        }
    }

    /** Signs out of an OAuth-backed MCP server on a machine. */
    fun mcpLogout(machine: String = "", name: String, onDone: (String?) -> Unit = {}) {
        scope.launch(Dispatchers.IO) {
            val r = ask("mcp.logout", "machine" to machine, "name" to name)
            withContext(Dispatchers.Main) { onDone(r.error) }
        }
    }

    /** Removes an MCP server from a machine. */
    fun mcpRemove(machine: String = "", name: String, onDone: (String?) -> Unit = {}) {
        scope.launch(Dispatchers.IO) {
            val r = ask("mcp.remove", "machine" to machine, "name" to name)
            withContext(Dispatchers.Main) { onDone(r.error) }
        }
    }

    /** Edits a previous user message in a conversation, forking a clean branch. */
    suspend fun editMessage(tabId: String, entryId: String, text: String): Reply =
        ask("edit", "tab" to tabId, "entry_id" to entryId, "text" to text)

    /** Switches a conversation to a sibling branch entry. */
    fun switchBranch(tabId: String, entryId: String) =
        send("branch", "tab" to tabId, "entry_id" to entryId)

    /** Lists files on a machine (or "mitosis" for the Mitosis shared file pack). */
    suspend fun fsList(machine: String, path: String = ""): Pair<FsList?, String?> {
        val r = ask("fs.list", "machine" to machine, "path" to path)
        return parseFsList(r) to r.error
    }

    /** Reads a file from a machine (or "mitosis" for the Mitosis shared file pack). */
    suspend fun fsRead(machine: String, path: String): Pair<FsFile?, String?> {
        val r = ask("fs.read", "machine" to machine, "path" to path)
        return parseFsFile(r) to r.error
    }

    /** Writes a file on a machine (or "mitosis" for the Mitosis shared file pack). */
    suspend fun fsWrite(machine: String, path: String, content: String, modTime: Long = 0L, binary: Boolean = false): Pair<Long?, String?> {
        val r = ask("fs.write", "machine" to machine, "path" to path, "content" to content, "binary" to binary, "mod_time" to modTime)
        val newMod = r.obj?.optLong("mod_time")
        return newMod to r.error
    }

    /** Deletes a file from the Mitosis shared file pack (or machine). */
    suspend fun fsDelete(machine: String, path: String): String? =
        ask("fs.delete", "machine" to machine, "path" to path).error

    /** Fuzzy-finds files under a root on a machine (or "mitosis" for the Mitosis shared file pack). */
    suspend fun fsFind(machine: String, root: String = "", query: String, limit: Int = 40): Pair<List<FsMatch>, String?> {
        val r = ask("fs.find", "machine" to machine, "path" to root, "query" to query, "limit" to limit)
        return parseFsFind(r) to r.error
    }
}

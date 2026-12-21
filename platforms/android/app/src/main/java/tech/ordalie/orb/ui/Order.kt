package tech.ordalie.orb.ui

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import kotlinx.coroutines.delay

/**
 * A list's order as a finger may see it (docs/DESIGN.md, Motion, "Sidebar order"): the true order
 * held still while [order] is told it is holding (a finger down, the list scrolling, a search open)
 * and for [settle] ms after, then given way to at most once every [every] ms, so a row never moves
 * between seeing it and tapping it. What leaves goes at once; what arrives while held waits at the end,
 * except what the user put back themselves (an undone archive): it returns to its place at once.
 */
class HeldOrder<K>(private val settle: Long = 1_500L, private val every: Long = 2_000L) {
    private var shown: List<K>? = null
    private var truth: List<K> = emptyList()
    private var held = false
    private var touched = Long.MIN_VALUE / 2
    private var applied = Long.MIN_VALUE / 2

    /**
     * What to show of [truth] at [now]; [holding] while a finger is down, the list scrolls or a search
     * is open. [back] is what the user put back, by its former index: there it shows, held or not.
     */
    fun order(truth: List<K>, now: Long, holding: Boolean, back: Map<K, Int> = emptyMap()): List<K> {
        val truth = putBack(truth, back)
        this.truth = truth
        // Holding counts as touching for as long as it lasts, so the wait starts when it ends.
        if (holding || held) touched = now
        held = holding
        val kept = shown?.let { putBack(keep(it, truth), back) } ?: truth
        val free = !holding && now - touched >= settle && now - applied >= every
        shown = if (free && kept != truth) truth.also { applied = now } else kept
        return shown!!
    }

    /** How long until the true order may show, for the caller to ask again then; null when it shows. */
    fun wait(now: Long): Long? =
        if (shown == null || shown == truth) null else (maxOf(touched + settle, applied + every) - now).coerceAtLeast(0L)

    companion object {
        /** [shown] as far as [truth] still has it, in its own order, then what [truth] adds, in [truth]'s. */
        fun <K> keep(shown: List<K>, truth: List<K>): List<K> {
            val now = truth.toHashSet()
            val kept = shown.filter { it in now }
            val seen = kept.toHashSet()
            return kept + truth.filter { it !in seen }
        }

        /** [list] with each key of [back] it holds moved to that key's index, the lowest first. */
        fun <K> putBack(list: List<K>, back: Map<K, Int>): List<K> {
            if (back.isEmpty()) return list
            val out = list.toMutableList()
            back.entries.filter { it.key in out }.sortedBy { it.value }.forEach { (k, at) -> out.remove(k); out.add(at.coerceIn(0, out.size), k) }
            return out
        }
    }
}

/** [truth] as [HeldOrder] lets it show, [back] put back where it was; asked again by itself when a held change may apply. */
@Composable
fun <K> rememberHeldOrder(truth: List<K>, holding: Boolean, back: Map<K, Int> = emptyMap()): List<K> {
    val order = remember { HeldOrder<K>() }
    var tick by remember { mutableIntStateOf(0) }
    val shown = remember(truth, holding, tick, back) { order.order(truth, Clock.now(), holding, back) }
    val wait = remember(shown, truth, holding, tick) { order.wait(Clock.now()) }
    LaunchedEffect(wait, tick) { if (wait != null && !holding) { delay(wait); tick++ } }
    return shown
}

/** Says whether a finger is down anywhere on it, watching before what it holds and taking nothing from it. */
fun Modifier.touching(set: (Boolean) -> Unit) = pointerInput(Unit) {
    awaitEachGesture {
        awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
        set(true)
        try {
            do { val e = awaitPointerEvent(PointerEventPass.Initial) } while (e.changes.any { it.pressed })
        } finally { set(false) }
    }
}

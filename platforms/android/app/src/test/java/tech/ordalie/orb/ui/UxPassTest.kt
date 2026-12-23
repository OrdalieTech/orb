package tech.ordalie.orb.ui

import android.content.ComponentName
import android.content.Intent
import android.content.IntentFilter
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.File
import java.nio.file.Files
import org.json.JSONArray
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowEnvironment
import org.robolectric.shadows.ShadowLooper
import tech.ordalie.orb.OrbApp
import tech.ordalie.orb.core.Block
import tech.ordalie.orb.core.Span
import tech.ordalie.orb.core.Model
import tech.ordalie.orb.core.Tab

@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-xxhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class UxPassTest {
    @get:Rule val compose = createEmptyComposeRule()

    private val dir = Files.createTempDirectory("orb-ux-test").toFile()
    private val feed = File(dir, "feed").apply { writeText("") }
    private val app get() = ApplicationProvider.getApplicationContext<OrbApp>()
    private val rt get() = app.runtime

    @After
    fun tearDown() {
        dir.deleteRecursively()
    }

    private fun setupStubOrb() {
        val lib = app.applicationInfo.nativeLibraryDir?.let(::File) ?: dir.also { app.applicationInfo.nativeLibraryDir = it.path }
        File(lib.apply { mkdirs() }, "liborb.so").apply {
            writeText("#!/bin/sh\nexec /usr/bin/tail -f '${feed.path}'\n")
            setExecutable(true)
        }
        ShadowEnvironment.addExternalDir(File(dir, "storage").path)
    }

    private fun launch(content: @Composable () -> Unit) {
        val bare = ComponentName(app, ComponentActivity::class.java)
        shadowOf(app.packageManager).apply {
            addActivityIfNotPresent(bare)
            addIntentFilterForActivity(bare, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) })
        }
        ActivityScenario.launch(ComponentActivity::class.java).onActivity {
            it.setContent { OrbTheme { content() } }
        }
        compose.waitForIdle()
    }

    /** The assistant's paragraphs and headings read -0.017 em tighter; inline code in them keeps 0 (DESIGN.md, "Type"). */
    @Test
    fun assistantProseReadsTighterButItsInlineCodeDoesNot() {
        fun block(type: String, vararg spans: Span) = Block(type, 1, "", 0, spans.toList(), "", "", emptyList(), emptyList())
        launch {
            Column {
                Markdown(block("p", Span("Run ", false, false, false, false, ""), Span("make check", false, false, true, false, "")))
                Markdown(block("h", Span("The plan", false, false, false, false, "")))
            }
        }
        fun layout(text: String) = mutableListOf<TextLayoutResult>().also { r ->
            compose.onNodeWithText(text).performSemanticsAction(SemanticsActions.GetTextLayoutResult) { it(r) }
        }.single()
        val p = layout("Run make check")
        assertEquals(Tight, p.layoutInput.style.letterSpacing)
        assertEquals(0.sp, p.layoutInput.text.spanStyles.single { it.start == 4 }.item.letterSpacing)
        assertEquals(Tight, layout("The plan").layoutInput.style.letterSpacing)
    }

    @Test
    fun markdownSpansAndUserTokensAttachClickableLinks() {
        val clicked = mutableListOf<String>()
        val md = spans(
            listOf(
                Span("See ", false, false, false, false, ""),
                Span("Ordalie", false, false, false, false, "https://ordalie.tech"),
                Span(" or ", false, false, false, false, ""),
                Span("mail", false, false, false, false, "mailto:hi@ordalie.tech"),
            ),
            code = Color.Gray,
            codeBg = Color.LightGray,
            onLink = { clicked += it },
        )
        val mdLinks = md.getLinkAnnotations(0, md.length)
        assertEquals(2, mdLinks.size)
        assertEquals("https://ordalie.tech", (mdLinks[0].item as LinkAnnotation.Url).url)
        assertEquals("mailto:hi@ordalie.tech", (mdLinks[1].item as LinkAnnotation.Url).url)
        mdLinks[0].item.linkInteractionListener?.onClick(mdLinks[0].item)
        assertEquals(listOf("https://ordalie.tech"), clicked)

        // User bubble bare URLs: strip trailing punctuation, balance parens, skip @file paths.
        val bubble = tokens(
            "Check https://example.com/a(b). Also (https://ordalie.tech/docs) and @https://not-a-link/file.kt!",
            fg = Color.Black,
            bg = Color.White,
            onLink = { clicked += it },
        )
        val bubbleLinks = bubble.getLinkAnnotations(0, bubble.length)
        assertEquals(2, bubbleLinks.size)
        assertEquals("https://example.com/a(b)", (bubbleLinks[0].item as LinkAnnotation.Url).url)
        assertEquals("https://ordalie.tech/docs", (bubbleLinks[1].item as LinkAnnotation.Url).url)
    }

    @Test
    fun homeKeepsPromptBoxAndSendVisibleInTightKeyboardViewport() {
        setupStubOrb()
        feed.appendText(
            JSONObject()
                .put("t", "state")
                .put("self", "me")
                .put("up", true)
                .put("summary", "2 working · 3 devices")
                .put("tabs", JSONArray())
                .toString() + "\n",
        )
        feed.appendText(
            JSONObject()
                .put("t", "home")
                .put(
                    "machines",
                    JSONArray()
                        .put(JSONObject().put("id", "me").put("name", "phone").put("self", true).put("connected", true))
                        .put(JSONObject().put("id", "mac").put("name", "macbook").put("self", false).put("connected", true).put("launch", true)),
                )
                .put("entries", JSONArray())
                .toString() + "\n",
        )
        ShadowLooper.idleMainLooper()

        launch {
            val scope = rememberCoroutineScope()
            val nav = remember { Nav(rt, scope) }
            val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
            Box(Modifier.size(390.dp, 340.dp)) {
                Column(Modifier.fillMaxSize()) {
                    Home(c)
                }
            }
        }

        val sendNode = compose.onNodeWithContentDescription("send")
        sendNode.assertIsDisplayed()
        val bounds = sendNode.fetchSemanticsNode().boundsInRoot
        assertTrue("send button must have non-zero height", bounds.height > 0f)
        assertTrue("send button must have non-zero width", bounds.width > 0f)
        val rootBounds = compose.onRoot().fetchSemanticsNode().boundsInRoot
        assertTrue("send button bottom (${bounds.bottom}) must be inside viewport (${rootBounds.bottom})", bounds.bottom <= rootBounds.bottom + 1f)
    }

    @Test
    fun viewerSwipesBetweenImagesAndATapOnTheVeilCloses() {
        setupStubOrb()
        var closed = false
        launch {
            val scope = rememberCoroutineScope()
            val nav = remember { Nav(rt, scope) }
            val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
            Viewer(ImageGallery("t1", listOf("img-1", "img-2", "img-3"), index = 0), c) { closed = true }
        }

        compose.onNodeWithContentDescription("image 1 of 3").assertIsDisplayed()

        compose.onRoot().performTouchInput { swipeLeft() }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("image 2 of 3").assertIsDisplayed()

        // Nothing loaded, it is all veil: a tap on it closes, once it is no double tap.
        compose.onRoot().performTouchInput { click(center) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        assertTrue(closed)
    }

    @Test
    fun promptBoxAndHeaderExposeVectorIconContentDescriptions() {
        setupStubOrb()
        var busy by mutableStateOf(false)
        launch {
            val scope = rememberCoroutineScope()
            val nav = remember { Nav(rt, scope) }
            val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
            val tab = Tab(id = "t1", title = "chat", where = "phone", cwd = "/", peer = "me", busy = busy, model = "claude")
            Column(Modifier.fillMaxSize()) {
                Header("Settings", back = {})
                PromptBox(tab, c, emptyList()) {}
            }
        }

        compose.onNodeWithContentDescription("back").assertIsDisplayed()
        compose.onNodeWithContentDescription("attach").assertIsDisplayed()
        compose.onNodeWithContentDescription("send").assertIsDisplayed()

        busy = true
        compose.waitForIdle()
        compose.onNodeWithContentDescription("stop").assertIsDisplayed()
    }

    @Test
    fun homeRouteFolderStopOffersTheMachinesFolders() {
        setupStubOrb()
        val foldersJson = JSONArray()
        listOf("/work/alpha-service", "/work/beta-platform", "/work/gamma-engine", "/work/delta-studio", "/work/epsilon-core", "/work/zeta-mobile").forEach {
            foldersJson.put(JSONObject().put("cwd", it))
        }
        feed.appendText(
            JSONObject()
                .put("t", "state")
                .put("self", "me")
                .put("up", true)
                .put("tabs", JSONArray())
                .toString() + "\n",
        )
        feed.appendText(
            JSONObject()
                .put("t", "home")
                .put(
                    "machines",
                    JSONArray()
                        .put(JSONObject().put("id", "me").put("name", "phone").put("self", true).put("connected", true))
                        .put(
                            JSONObject()
                                .put("id", "mac")
                                .put("name", "macbook")
                                .put("self", false)
                                .put("connected", true)
                                .put("launch", true)
                                .put("folders", foldersJson),
                        ),
                )
                .put("entries", JSONArray())
                .toString() + "\n",
        )
        val until = System.currentTimeMillis() + 10_000
        while (rt.view.home.machines.size < 2) {
            check(System.currentTimeMillis() < until) { "view never received home machines" }
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }

        // Machine cards gave way to the route: its folder stop offers the machine's folders, and any other.
        var picked: Picker? = null
        launch {
            val scope = rememberCoroutineScope()
            val nav = remember { Nav(rt, scope).also { it.target = "mac" to "" } }
            val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, { picked = it }) {} }
            Column(Modifier.fillMaxSize()) {
                Home(c)
            }
        }

        compose.onNodeWithText("macbook").assertIsDisplayed()
        compose.onNodeWithContentDescription("folder default").performClick()
        compose.waitForIdle()
        val folders = picked!!
        assertTrue(folders.title, folders.title.contains("macbook"))
        listOf("default", "/work/alpha-service", "/work/zeta-mobile", "another folder…").forEach { assertTrue("$it is offered", it in folders.options) }
    }

    @Test
    fun modelSheetFiltersAsYouTypeAndGroupsByProviderWithReasoningKeys() {
        setupStubOrb()
        val tab = Tab(
            id = "t1",
            title = "chat",
            where = "this phone",
            cwd = "/",
            peer = "me",
            model = "anthropic/claude-sonnet-4",
            thinking = "medium",
            models = listOf(Model("anthropic/claude-sonnet-4", "Claude Sonnet 4", older = true), Model("openai/gpt-5", "GPT-5", 55.0), Model("openai/gpt-4o", "GPT-4o", older = true)),
            levels = listOf("off", "low", "medium", "high", "max"),
        )
        launch {
            val scope = rememberCoroutineScope()
            val nav = remember { Nav(rt, scope) }
            val c = remember { Ctx(rt, nav, mutableStateListOf(), {}, app, null, {}, {}, {}) {} }
            AnimatedVisibility(visible = true) {
                ModelSheet(tab, c) {}
            }
        }

        // The panel's content: typing filters (no search box), models by provider, the current one ticked, reasoning keys, providers ›.
        compose.onNodeWithText("providers ›").assertIsDisplayed()
        compose.onNodeWithText("filter 3 models").assertIsDisplayed()
        compose.onNodeWithText("Claude Sonnet 4").assertIsDisplayed()
        compose.onAllNodesWithText("GPT-4o").assertCountEquals(0)
        compose.onNodeWithText("scores: Artificial Analysis").assertExists()
        compose.onNodeWithText("1 older model").performScrollTo().performClick()
        compose.onNodeWithText("GPT-4o").assertExists()
        compose.onAllNodesWithText("in use").assertCountEquals(0)
        listOf("off", "low", "medium", "high", "max").forEach { compose.onNodeWithText(it).assertExists() }
        compose.onNodeWithContentDescription("filter models").performTextInput("gpt")
        compose.waitForIdle()
        compose.onAllNodesWithText("Claude Sonnet 4").assertCountEquals(0)
        compose.onNodeWithText("GPT-5").assertIsDisplayed()
    }
}

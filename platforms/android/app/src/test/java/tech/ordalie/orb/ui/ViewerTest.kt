package tech.ordalie.orb.ui

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The image viewer's zoom: fit to 8×, about the fingers or the tap, never panned past the image's edges. */
class ViewerTest {
    private val view = Size(400f, 800f)
    /** A 960×540 chart fitted on a 400×800 phone: 400×225. */
    private val fit = fitIn(Size(960f, 540f), view)

    private fun assertPan(x: Float, y: Float, lens: Lens) {
        assertEquals(x, lens.pan.x, 1e-3f)
        assertEquals(y, lens.pan.y, 1e-3f)
    }

    @Test fun fitsInsideItsBoxKeepingItsAspect() {
        assertEquals(Size(400f, 225f), fit)
        assertEquals(Size(200f, 400f), fitIn(Size(100f, 200f), Size(400f, 400f)))
        assertEquals(Size.Zero, fitIn(Size(0f, 10f), view))
    }

    @Test fun panningStopsAtTheImagesEdges() {
        // At 2× the image is 800 wide, 200 past each side of the view, and 450 high: inside the 800, so centred.
        assertEquals(Offset(200f, 0f), clampPan(Offset(500f, 300f), fit, 2f, view))
        assertEquals(Offset(-200f, 0f), clampPan(Offset(-500f, -300f), fit, 2f, view))
        assertEquals(Offset.Zero, clampPan(Offset(80f, 80f), fit, 1f, view))
    }

    @Test fun zoomKeepsThePointUnderTheFingers() {
        val focus = Offset(100f, 0f)
        val z = zoomAbout(Lens(), 1.5f, focus, fit, view)
        assertEquals(1.5f, z.zoom, 1e-4f)
        // The image's point under the focus, (focus - pan) / zoom, is where it was: 100 from its centre.
        assertEquals(100f, (focus.x - z.pan.x) / z.zoom, 1e-3f)
        assertPan(-50f, 0f, z)
        // Off centre vertically while the image is shorter than the view: it stays centred that way.
        assertPan(-50f, 0f, zoomAbout(Lens(), 1.5f, Offset(100f, 300f), fit, view))
    }

    @Test fun zoomStaysBetweenFitAndEightTimes() {
        assertEquals(MaxZoom, zoomAbout(Lens(6f), 4f, Offset.Zero, fit, view).zoom, 0f)
        assertEquals(Lens(), zoomAbout(Lens(2f, Offset(100f, 0f)), 0.1f, Offset.Zero, fit, view))
    }

    @Test fun aDoubleTapGoesToTwoAndAHalfThereAndBack() {
        val at = Offset(120f, 0f)
        val z = doubleTap(Lens(), at, fit, view)
        assertEquals(2.5f, z.zoom, 0f)
        assertPan(-180f, 0f, z)
        assertEquals(Lens(), doubleTap(z, at, fit, view))
    }

    @Test fun zoomingOutAtAnEdgeKeepsTheImageOverTheView() {
        // At 4× against the right edge, halving about a point near it would leave 5 of veil: it stops at the edge, (800 - 400) / 2.
        assertPan(-200f, 0f, zoomAbout(Lens(4f, Offset(-600f, 0f)), 0.5f, Offset(190f, 0f), fit, view))
    }

    @Test fun aTapOffTheImageIsOnTheVeil() {
        assertTrue(onImage(Offset(0f, 100f), Lens(), fit))
        assertFalse(onImage(Offset(0f, 120f), Lens(), fit))
        assertTrue(onImage(Offset(0f, 120f), Lens(2f), fit))
        assertFalse(onImage(Offset(-150f, 0f), Lens(1f, Offset(100f, 0f)), fit))
    }

    @Test fun theZoomShowsOnlyOnceZoomed() {
        assertEquals("", zoomLabel(1f))
        assertEquals("250%", zoomLabel(2.5f))
        assertEquals("800%", zoomLabel(MaxZoom))
    }
}

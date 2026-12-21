package tech.ordalie.orb.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

enum class IconDir { Up, Down, Left, Right }

/**
 * Bytesize Icons (MIT) 32x32 architectural grid helper.
 * Sharp StrokeCap.Butt + StrokeJoin.Miter, consistent 2.25/32 stroke thickness.
 */
private class BytesizeScope(
    val draw: DrawScope,
    val color: Color,
    val strokePx: Float,
) {
    val style = Stroke(width = strokePx, cap = StrokeCap.Butt, join = StrokeJoin.Miter)

    fun px(v: Float): Float = draw.size.width * (v / 32f)
    fun pt(x: Float, y: Float): Offset = Offset(px(x), px(y))

    fun line(x1: Float, y1: Float, x2: Float, y2: Float) {
        draw.drawLine(color, pt(x1, y1), pt(x2, y2), strokePx, StrokeCap.Butt)
    }

    fun circle(cx: Float, cy: Float, r: Float, fill: Boolean = false) {
        if (fill) {
            draw.drawCircle(color, radius = px(r), center = pt(cx, cy))
        } else {
            draw.drawCircle(color, radius = px(r), center = pt(cx, cy), style = style)
        }
    }

    fun rect(x: Float, y: Float, w: Float, h: Float, fill: Boolean = false, alpha: Float = 1f) {
        val c = if (alpha == 1f) color else color.copy(alpha = alpha)
        if (fill) {
            draw.drawRect(c, topLeft = pt(x, y), size = Size(px(w), px(h)))
        } else {
            draw.drawRect(c, topLeft = pt(x, y), size = Size(px(w), px(h)), style = style)
        }
    }

    fun path(fill: Boolean = false, build: PathBuilder.() -> Unit) {
        val p = Path()
        PathBuilder(p, this).build()
        if (fill) {
            draw.drawPath(p, color = color)
        } else {
            draw.drawPath(p, color = color, style = style)
        }
    }

    fun arc(x: Float, y: Float, w: Float, h: Float, startAngle: Float, sweepAngle: Float) {
        draw.drawArc(
            color = color,
            startAngle = startAngle,
            sweepAngle = sweepAngle,
            useCenter = false,
            topLeft = pt(x, y),
            size = Size(px(w), px(h)),
            style = style,
        )
    }
}

private class PathBuilder(private val p: Path, private val s: BytesizeScope) {
    fun moveTo(x: Float, y: Float) = p.moveTo(s.px(x), s.px(y))
    fun lineTo(x: Float, y: Float) = p.lineTo(s.px(x), s.px(y))
    fun cubicTo(x1: Float, y1: Float, x2: Float, y2: Float, x3: Float, y3: Float) =
        p.cubicTo(s.px(x1), s.px(y1), s.px(x2), s.px(y2), s.px(x3), s.px(y3))
    fun close() = p.close()
}

@Composable
private fun BytesizeCanvas(
    color: Color,
    modifier: Modifier = Modifier,
    size: Dp,
    strokeWidth: Dp = Dp.Unspecified,
    block: BytesizeScope.() -> Unit,
) = Canvas(modifier.size(size)) {
    val stroke = if (strokeWidth == Dp.Unspecified) this.size.width * 2.25f / 32f else strokeWidth.toPx()
    BytesizeScope(this, color, stroke).block()
}

/** Crisp architectural up-arrow for the circular send / steer button. */
@Composable
fun SendIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(6f, 12f)
            lineTo(16f, 3f)
            lineTo(26f, 12f)
        }
        line(16f, 3f, 16f, 29f)
    }

/** Crisp architectural square for the circular stop button. */
@Composable
fun StopIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 12.dp) =
    BytesizeCanvas(color, modifier, size) {
        rect(7f, 7f, 18f, 18f, fill = true)
    }

/** Crisp vector paperclip for attaching / citing files and images. */
@Composable
fun AttachIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(23f, 11f)
            lineTo(13.5f, 20.5f)
            cubicTo(11f, 23f, 7f, 19f, 9.5f, 16.5f)
            lineTo(20f, 6f)
            cubicTo(24f, 2f, 30f, 8f, 26f, 12f)
            lineTo(14f, 24f)
            cubicTo(9f, 29f, 2f, 22f, 7f, 17f)
            lineTo(17f, 7f)
        }
    }

/** Crisp left chevron for screen headers. */
@Composable
fun BackIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 20.dp) =
    ChevronIcon(IconDir.Left, color, modifier, size)

/** Symmetric × for closing tabs, notices, viewer, and chips. */
@Composable
fun CloseIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp, strokeWidth: Dp = Dp.Unspecified) =
    BytesizeCanvas(color, modifier, size, strokeWidth) {
        line(5f, 27f, 27f, 5f)
        line(27f, 27f, 5f, 5f)
    }

/** Directional chevron for disclosure rows, dropdowns, and navigation hints. */
@Composable
fun ChevronIcon(dir: IconDir, color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp, strokeWidth: Dp = Dp.Unspecified) =
    BytesizeCanvas(color, modifier, size, strokeWidth) {
        path {
            when (dir) {
                IconDir.Right -> {
                    moveTo(12f, 6f)
                    lineTo(22f, 16f)
                    lineTo(12f, 26f)
                }
                IconDir.Left -> {
                    moveTo(20f, 6f)
                    lineTo(10f, 16f)
                    lineTo(20f, 26f)
                }
                IconDir.Down -> {
                    moveTo(6f, 12f)
                    lineTo(16f, 22f)
                    lineTo(26f, 12f)
                }
                IconDir.Up -> {
                    moveTo(6f, 20f)
                    lineTo(16f, 10f)
                    lineTo(26f, 20f)
                }
            }
        }
    }

/** Crisp aligned >_ vector for the terminal button. */
@Composable
fun TerminalIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(4f, 9f)
            lineTo(13f, 16f)
            lineTo(4f, 23f)
        }
        line(15f, 23f, 28f, 23f)
    }

/** Three centered horizontal squares for overflow menus. */
@Composable
fun MoreIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) =
    BytesizeCanvas(color, modifier, size) {
        circle(7f, 16f, 2.2f, fill = true)
        circle(16f, 16f, 2.2f, fill = true)
        circle(25f, 16f, 2.2f, fill = true)
    }

/** Symmetric + icon for add / pair / cite actions. */
@Composable
fun PlusIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp, strokeWidth: Dp = Dp.Unspecified) =
    BytesizeCanvas(color, modifier, size, strokeWidth) {
        line(16f, 4f, 16f, 28f)
        line(4f, 16f, 28f, 16f)
    }

/** Directional arrow for peer exchanges and terminal keys. */
@Composable
fun ArrowIcon(dir: IconDir, color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp, strokeWidth: Dp = Dp.Unspecified) =
    BytesizeCanvas(color, modifier, size, strokeWidth) {
        when (dir) {
            IconDir.Left -> {
                line(28f, 16f, 5f, 16f)
                path {
                    moveTo(13f, 8f)
                    lineTo(5f, 16f)
                    lineTo(13f, 24f)
                }
            }
            IconDir.Right -> {
                line(4f, 16f, 27f, 16f)
                path {
                    moveTo(19f, 8f)
                    lineTo(27f, 16f)
                    lineTo(19f, 24f)
                }
            }
            IconDir.Up -> {
                line(16f, 28f, 16f, 5f)
                path {
                    moveTo(8f, 13f)
                    lineTo(16f, 5f)
                    lineTo(24f, 13f)
                }
            }
            IconDir.Down -> {
                line(16f, 4f, 16f, 27f)
                path {
                    moveTo(8f, 19f)
                    lineTo(16f, 27f)
                    lineTo(24f, 19f)
                }
            }
        }
    }

/** An archive box: its lid, the box under it and a handle slot. */
@Composable
fun ArchiveIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp) =
    BytesizeCanvas(color, modifier, size) {
        rect(2f, 5f, 28f, 7f)
        path {
            moveTo(5f, 12f)
            lineTo(5f, 28f)
            lineTo(27f, 28f)
            lineTo(27f, 12f)
        }
        line(12f, 18f, 20f, 18f)
    }

/** A bin: its lid with a handle, the bin and two ribs. */
@Composable
fun TrashIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp) =
    BytesizeCanvas(color, modifier, size) {
        line(3f, 8f, 29f, 8f)
        path {
            moveTo(12f, 8f)
            lineTo(12f, 4f)
            lineTo(20f, 4f)
            lineTo(20f, 8f)
        }
        path {
            moveTo(7f, 8f)
            lineTo(9f, 28f)
            lineTo(23f, 28f)
            lineTo(25f, 8f)
        }
        line(13f, 13f, 13f, 23f)
        line(19f, 13f, 19f, 23f)
    }

/** Bytesize folder outline with top rule. */
@Composable
fun FolderIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(2f, 26f)
            lineTo(30f, 26f)
            lineTo(30f, 7f)
            lineTo(14f, 7f)
            lineTo(10f, 4f)
            lineTo(2f, 4f)
            close()
        }
        line(30f, 12f, 2f, 12f)
    }

/** Crisp 2x2 architectural swatch icon for machine channel color selection. */
@Composable
fun PaletteIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        rect(4f, 4f, 10f, 10f, fill = true, alpha = 1f)
        rect(18f, 4f, 10f, 10f, fill = true, alpha = 0.65f)
        rect(4f, 18f, 10f, 10f, fill = true, alpha = 0.65f)
        rect(18f, 18f, 10f, 10f, fill = true, alpha = 0.35f)
    }

/** Minimalist CPU / node icon for machine telemetry headers. */
@Composable
fun CpuIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        rect(8f, 8f, 16f, 16f)
        line(12f, 3f, 12f, 8f)
        line(20f, 3f, 20f, 8f)
        line(12f, 24f, 12f, 29f)
        line(20f, 24f, 20f, 29f)
        line(3f, 12f, 8f, 12f)
        line(3f, 20f, 8f, 20f)
        line(24f, 12f, 29f, 12f)
        line(24f, 20f, 29f, 20f)
    }

/** Bytesize document outline with folded corner. */
@Composable
fun FileIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(6f, 2f)
            lineTo(6f, 30f)
            lineTo(26f, 30f)
            lineTo(26f, 10f)
            lineTo(18f, 2f)
            close()
        }
        path {
            moveTo(18f, 2f)
            lineTo(18f, 10f)
            lineTo(26f, 10f)
        }
    }

/** Bytesize angle brackets `</>` for source code files. */
@Composable
fun CodeIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(10f, 9f)
            lineTo(3f, 17f)
            lineTo(10f, 25f)
        }
        path {
            moveTo(22f, 9f)
            lineTo(29f, 17f)
            lineTo(22f, 25f)
        }
        line(18f, 7f, 14f, 27f)
    }

/** Bytesize image frame with sun circle and mountain peaks. */
@Composable
fun ImageIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        rect(2f, 2f, 28f, 28f)
        circle(10f, 9f, 3f)
        path {
            moveTo(2f, 24f)
            lineTo(10f, 16f)
            lineTo(16f, 22f)
            lineTo(23f, 14f)
            lineTo(30f, 22f)
        }
    }

/** Bytesize video camera outline. */
@Composable
fun VideoIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        rect(2f, 8f, 20f, 16f)
        path {
            moveTo(22f, 13f)
            lineTo(30f, 8f)
            lineTo(30f, 24f)
            lineTo(22f, 19f)
            close()
        }
    }

/** Bespoke Orb Mitosis twin interlocking cells for shared files. */
@Composable
fun SharedIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        circle(11f, 16f, 8f)
        circle(21f, 16f, 8f)
    }

/** Bytesize magnifying glass for search inputs. */
@Composable
fun SearchIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        circle(14f, 14f, 11f)
        line(22f, 22f, 30f, 30f)
    }

/** Bytesize overlapping sheets for copying code blocks. */
@Composable
fun CopyIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 13.dp) =
    BytesizeCanvas(color, modifier, size) {
        rect(10f, 10f, 18f, 20f)
        path {
            moveTo(22f, 10f)
            lineTo(22f, 4f)
            lineTo(4f, 4f)
            lineTo(4f, 22f)
            lineTo(10f, 22f)
        }
    }

/** Bytesize checkmark. */
@Composable
fun CheckIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(2f, 20f)
            lineTo(12f, 28f)
            lineTo(30f, 4f)
        }
    }

/** Bytesize external link arrow. */
@Composable
fun ExternalIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(14f, 9f)
            lineTo(3f, 9f)
            lineTo(3f, 29f)
            lineTo(23f, 29f)
            lineTo(23f, 18f)
        }
        path {
            moveTo(18f, 4f)
            lineTo(28f, 4f)
            lineTo(28f, 14f)
        }
        line(28f, 4f, 14f, 18f)
    }

/** Bytesize pencil for inline message editing. */
@Composable
fun EditIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 13.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(30f, 7f)
            lineTo(25f, 2f)
            lineTo(5f, 22f)
            lineTo(3f, 29f)
            lineTo(10f, 27f)
            close()
        }
        line(21f, 6f, 26f, 11f)
        line(5f, 22f, 10f, 27f)
    }

/** Bytesize git branch / fork mark. */
@Composable
fun BranchIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 13.dp) =
    BytesizeCanvas(color, modifier, size) {
        circle(8f, 7f, 3.5f)
        circle(8f, 25f, 3.5f)
        circle(24f, 9f, 3.5f)
        line(8f, 10.5f, 8f, 21.5f)
        path {
            moveTo(24f, 12.5f)
            cubicTo(24f, 20f, 8f, 18f, 8f, 21.5f)
        }
    }

/** Bytesize activity pulse for background jobs. */
@Composable
fun ActivityIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(4f, 16f)
            lineTo(11f, 16f)
            lineTo(14f, 29f)
            lineTo(18f, 3f)
            lineTo(21f, 16f)
            lineTo(28f, 16f)
        }
    }

/** Bytesize eye for scout processes. */
@Composable
fun EyeIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(2f, 16f)
            cubicTo(7f, 7f, 25f, 7f, 30f, 16f)
            cubicTo(25f, 25f, 7f, 25f, 2f, 16f)
            close()
        }
        circle(16f, 16f, 6f)
        circle(17f, 15f, 1.5f, fill = true)
    }

/** Bytesize lightning bolt for worker / subagent processes. */
@Composable
fun LightningIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        path {
            moveTo(18f, 13f)
            lineTo(26f, 2f)
            lineTo(8f, 13f)
            lineTo(14f, 19f)
            lineTo(6f, 30f)
            lineTo(24f, 19f)
            close()
        }
    }

/** Bytesize 2x2 sharp grid. */
@Composable
fun GridIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        rect(4f, 4f, 10f, 10f)
        rect(18f, 4f, 10f, 10f)
        rect(4f, 18f, 10f, 10f)
        rect(18f, 18f, 10f, 10f)
    }

/** Bytesize horizontal sliders with vertical ticks for options / settings. */
@Composable
fun OptionsIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        line(28f, 6f, 4f, 6f)
        line(28f, 16f, 4f, 16f)
        line(28f, 26f, 4f, 26f)
        line(24f, 3f, 24f, 9f)
        line(8f, 13f, 8f, 19f)
        line(20f, 23f, 20f, 29f)
    }

/** Bytesize circular reload arrow. */
@Composable
fun ReloadIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    BytesizeCanvas(color, modifier, size) {
        arc(4f, 4f, 24f, 24f, startAngle = -60f, sweepAngle = 290f)
        path {
            moveTo(29f, 4f)
            lineTo(29f, 12f)
            lineTo(21f, 12f)
        }
    }

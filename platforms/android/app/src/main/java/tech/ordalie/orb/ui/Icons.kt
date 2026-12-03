package tech.ordalie.orb.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

enum class IconDir { Up, Down, Left, Right }

/** Bold centered up-arrow for the circular send / steer button. */
@Composable
fun SendIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 2.2.dp.toPx()
        val cx = this.size.width / 2f
        val top = this.size.height * 0.20f
        val bottom = this.size.height * 0.80f
        val wingX = this.size.width * 0.28f
        val wingY = this.size.height * 0.48f
        drawLine(color, Offset(cx, bottom), Offset(cx, top), stroke, StrokeCap.Round)
        drawPath(
            Path().apply {
                moveTo(cx - wingX, wingY)
                lineTo(cx, top)
                lineTo(cx + wingX, wingY)
            },
            color = color,
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }

/** Centered rounded square for the circular stop button. */
@Composable
fun StopIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 12.dp) =
    Canvas(modifier.size(size)) {
        val r = 2.4.dp.toPx()
        drawRoundRect(
            color = color,
            topLeft = Offset.Zero,
            size = this.size,
            cornerRadius = CornerRadius(r, r),
        )
    }

/** Crisp vector paperclip for attaching / citing files and images. */
@Composable
fun AttachIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) =
    Canvas(modifier.size(size)) {
        val w = this.size.width
        val h = this.size.height
        val stroke = 1.9.dp.toPx()
        val path = Path().apply {
            moveTo(w * 0.72f, h * 0.34f)
            lineTo(w * 0.42f, h * 0.64f)
            cubicTo(w * 0.34f, h * 0.72f, w * 0.22f, h * 0.60f, w * 0.30f, h * 0.52f)
            lineTo(w * 0.62f, h * 0.20f)
            cubicTo(w * 0.74f, h * 0.08f, w * 0.92f, h * 0.26f, w * 0.80f, h * 0.38f)
            lineTo(w * 0.44f, h * 0.74f)
            cubicTo(w * 0.28f, h * 0.90f, w * 0.06f, h * 0.68f, w * 0.22f, h * 0.52f)
            lineTo(w * 0.52f, h * 0.22f)
        }
        drawPath(
            path = path,
            color = color,
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }

/** Crisp left chevron for screen headers. */
@Composable
fun BackIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 20.dp) =
    ChevronIcon(IconDir.Left, color, modifier, size, strokeWidth = 2.0.dp)

/** Symmetric × for closing tabs, notices, viewer, and chips. */
@Composable
fun CloseIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp, strokeWidth: Dp = 1.9.dp) =
    Canvas(modifier.size(size)) {
        val stroke = strokeWidth.toPx()
        val pad = this.size.width * 0.22f
        val end = this.size.width - pad
        drawLine(color, Offset(pad, pad), Offset(end, end), stroke, StrokeCap.Round)
        drawLine(color, Offset(end, pad), Offset(pad, end), stroke, StrokeCap.Round)
    }

/** Directional chevron for disclosure rows, dropdowns, and navigation hints. */
@Composable
fun ChevronIcon(dir: IconDir, color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp, strokeWidth: Dp = 1.9.dp) =
    Canvas(modifier.size(size)) {
        val stroke = strokeWidth.toPx()
        val w = this.size.width
        val h = this.size.height
        val path = Path().apply {
            when (dir) {
                IconDir.Right -> {
                    moveTo(w * 0.36f, h * 0.22f)
                    lineTo(w * 0.66f, h * 0.50f)
                    lineTo(w * 0.36f, h * 0.78f)
                }
                IconDir.Left -> {
                    moveTo(w * 0.64f, h * 0.22f)
                    lineTo(w * 0.34f, h * 0.50f)
                    lineTo(w * 0.64f, h * 0.78f)
                }
                IconDir.Down -> {
                    moveTo(w * 0.22f, h * 0.36f)
                    lineTo(w * 0.50f, h * 0.66f)
                    lineTo(w * 0.78f, h * 0.36f)
                }
                IconDir.Up -> {
                    moveTo(w * 0.22f, h * 0.64f)
                    lineTo(w * 0.50f, h * 0.34f)
                    lineTo(w * 0.78f, h * 0.64f)
                }
            }
        }
        drawPath(
            path = path,
            color = color,
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }

/** Crisp aligned >_ vector for the terminal button. */
@Composable
fun TerminalIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 2.0.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        drawPath(
            Path().apply {
                moveTo(w * 0.16f, h * 0.28f)
                lineTo(w * 0.44f, h * 0.50f)
                lineTo(w * 0.16f, h * 0.72f)
            },
            color = color,
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
        drawLine(
            color = color,
            start = Offset(w * 0.54f, h * 0.72f),
            end = Offset(w * 0.86f, h * 0.72f),
            strokeWidth = stroke,
            cap = StrokeCap.Round,
        )
    }

/** Three centered horizontal dots for overflow menus. */
@Composable
fun MoreIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) =
    Canvas(modifier.size(size)) {
        val r = 1.6.dp.toPx()
        val cy = this.size.height / 2f
        listOf(0.22f, 0.50f, 0.78f).forEach { f ->
            drawCircle(color, radius = r, center = Offset(this.size.width * f, cy))
        }
    }

/** Symmetric + icon for add / pair / cite actions. */
@Composable
fun PlusIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp, strokeWidth: Dp = 1.9.dp) =
    Canvas(modifier.size(size)) {
        val stroke = strokeWidth.toPx()
        val c = this.size.width / 2f
        val pad = this.size.width * 0.20f
        val end = this.size.width - pad
        drawLine(color, Offset(c, pad), Offset(c, end), stroke, StrokeCap.Round)
        drawLine(color, Offset(pad, c), Offset(end, c), stroke, StrokeCap.Round)
    }

/** Directional arrow for peer exchanges and terminal keys. */
@Composable
fun ArrowIcon(dir: IconDir, color: Color, modifier: Modifier = Modifier, size: Dp = 14.dp, strokeWidth: Dp = 1.9.dp) =
    Canvas(modifier.size(size)) {
        val stroke = strokeWidth.toPx()
        val w = this.size.width
        val h = this.size.height
        val cx = w / 2f
        val cy = h / 2f
        val head = Path()
        when (dir) {
            IconDir.Left -> {
                drawLine(color, Offset(w * 0.80f, cy), Offset(w * 0.22f, cy), stroke, StrokeCap.Round)
                head.moveTo(w * 0.46f, h * 0.26f)
                head.lineTo(w * 0.20f, cy)
                head.lineTo(w * 0.46f, h * 0.74f)
            }
            IconDir.Right -> {
                drawLine(color, Offset(w * 0.20f, cy), Offset(w * 0.78f, cy), stroke, StrokeCap.Round)
                head.moveTo(w * 0.54f, h * 0.26f)
                head.lineTo(w * 0.80f, cy)
                head.lineTo(w * 0.54f, h * 0.74f)
            }
            IconDir.Up -> {
                drawLine(color, Offset(cx, h * 0.80f), Offset(cx, h * 0.22f), stroke, StrokeCap.Round)
                head.moveTo(w * 0.26f, h * 0.46f)
                head.lineTo(cx, h * 0.20f)
                head.lineTo(w * 0.74f, h * 0.46f)
            }
            IconDir.Down -> {
                drawLine(color, Offset(cx, h * 0.20f), Offset(cx, h * 0.78f), stroke, StrokeCap.Round)
                head.moveTo(w * 0.26f, h * 0.54f)
                head.lineTo(cx, h * 0.80f)
                head.lineTo(w * 0.74f, h * 0.54f)
            }
        }
        drawPath(
            path = head,
            color = color,
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }

/** Crisp vector folder outline for directory headers and chips. */
@Composable
fun FolderIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.6.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val path = Path().apply {
            moveTo(w * 0.12f, h * 0.28f)
            lineTo(w * 0.42f, h * 0.28f)
            lineTo(w * 0.52f, h * 0.38f)
            lineTo(w * 0.88f, h * 0.38f)
            lineTo(w * 0.88f, h * 0.80f)
            lineTo(w * 0.12f, h * 0.80f)
            close()
        }
        drawPath(
            path = path,
            color = color,
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }

/** Crisp 2x2 swatch icon for machine channel color selection. */
@Composable
fun PaletteIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val w = this.size.width
        val h = this.size.height
        val cell = w * 0.34f
        val gap = w * 0.10f
        val startX = (w - (cell * 2 + gap)) / 2f
        val startY = (h - (cell * 2 + gap)) / 2f
        val r = CornerRadius(1.5.dp.toPx(), 1.5.dp.toPx())
        listOf(
            Offset(startX, startY) to 1f,
            Offset(startX + cell + gap, startY) to 0.65f,
            Offset(startX, startY + cell + gap) to 0.65f,
            Offset(startX + cell + gap, startY + cell + gap) to 0.35f,
        ).forEach { (pos, alpha) ->
            drawRoundRect(color.copy(alpha = alpha), topLeft = pos, size = Size(cell, cell), cornerRadius = r)
        }
    }

/** Minimalist CPU / node icon for machine telemetry headers. */
@Composable
fun CpuIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.5.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val pad = w * 0.26f
        val body = w - pad * 2
        drawRoundRect(
            color = color,
            topLeft = Offset(pad, pad),
            size = Size(body, body),
            cornerRadius = CornerRadius(1.5.dp.toPx(), 1.5.dp.toPx()),
            style = Stroke(width = stroke),
        )
        listOf(0.40f, 0.60f).forEach { f ->
            drawLine(color, Offset(w * f, h * 0.10f), Offset(w * f, pad), stroke, StrokeCap.Round)
            drawLine(color, Offset(w * f, h - pad), Offset(w * f, h * 0.90f), stroke, StrokeCap.Round)
            drawLine(color, Offset(w * 0.10f, h * f), Offset(pad, h * f), stroke, StrokeCap.Round)
            drawLine(color, Offset(w - pad, h * f), Offset(w * 0.90f, h * f), stroke, StrokeCap.Round)
        }
    }

/** Feather-style document outline with folded corner. */
@Composable
fun FileIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val body = Path().apply {
            moveTo(w * 0.22f, h * 0.12f)
            lineTo(w * 0.58f, h * 0.12f)
            lineTo(w * 0.80f, h * 0.34f)
            lineTo(w * 0.80f, h * 0.88f)
            lineTo(w * 0.22f, h * 0.88f)
            close()
        }
        val fold = Path().apply {
            moveTo(w * 0.58f, h * 0.12f)
            lineTo(w * 0.58f, h * 0.34f)
            lineTo(w * 0.80f, h * 0.34f)
        }
        val style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round)
        drawPath(body, color = color, style = style)
        drawPath(fold, color = color, style = style)
    }

/** Feather-style angle brackets `< >` for source code files. */
@Composable
fun CodeIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round)
        drawPath(
            Path().apply {
                moveTo(w * 0.36f, h * 0.26f)
                lineTo(w * 0.14f, h * 0.50f)
                lineTo(w * 0.36f, h * 0.74f)
            },
            color = color,
            style = style,
        )
        drawPath(
            Path().apply {
                moveTo(w * 0.64f, h * 0.26f)
                lineTo(w * 0.86f, h * 0.50f)
                lineTo(w * 0.64f, h * 0.74f)
            },
            color = color,
            style = style,
        )
    }

/** Feather-style image frame with sun dot and mountain horizon. */
@Composable
fun ImageIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val pad = w * 0.14f
        val r = 2.dp.toPx()
        drawRoundRect(
            color = color,
            topLeft = Offset(pad, pad),
            size = Size(w - pad * 2, h - pad * 2),
            cornerRadius = CornerRadius(r, r),
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
        drawCircle(color = color, radius = w * 0.06f, center = Offset(w * 0.36f, h * 0.36f))
        drawPath(
            Path().apply {
                moveTo(w * 0.18f, h * 0.78f)
                lineTo(w * 0.44f, h * 0.54f)
                lineTo(w * 0.60f, h * 0.68f)
                lineTo(w * 0.74f, h * 0.52f)
                lineTo(w * 0.84f, h * 0.66f)
            },
            color = color,
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }

/** Feather-style video camera outline. */
@Composable
fun VideoIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val r = 2.dp.toPx()
        val style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round)
        drawRoundRect(
            color = color,
            topLeft = Offset(w * 0.10f, h * 0.24f),
            size = Size(w * 0.54f, h * 0.52f),
            cornerRadius = CornerRadius(r, r),
            style = style,
        )
        drawPath(
            Path().apply {
                moveTo(w * 0.66f, h * 0.42f)
                lineTo(w * 0.90f, h * 0.28f)
                lineTo(w * 0.90f, h * 0.72f)
                lineTo(w * 0.66f, h * 0.58f)
                close()
            },
            color = color,
            style = style,
        )
    }

/** Feather-style share/network nodes icon for Mitosis shared files. */
@Composable
fun SharedIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val r = w * 0.11f
        val left = Offset(w * 0.24f, h * 0.50f)
        val topRight = Offset(w * 0.76f, h * 0.22f)
        val botRight = Offset(w * 0.76f, h * 0.78f)
        drawLine(color, Offset(left.x + r, left.y - r * 0.45f), Offset(topRight.x - r, topRight.y + r * 0.45f), stroke, StrokeCap.Round)
        drawLine(color, Offset(left.x + r, left.y + r * 0.45f), Offset(botRight.x - r, botRight.y - r * 0.45f), stroke, StrokeCap.Round)
        val style = Stroke(width = stroke)
        drawCircle(color, radius = r, center = left, style = style)
        drawCircle(color, radius = r, center = topRight, style = style)
        drawCircle(color, radius = r, center = botRight, style = style)
    }

/** Feather-style magnifying glass for search inputs. */
@Composable
fun SearchIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 15.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val center = Offset(w * 0.44f, h * 0.44f)
        val radius = w * 0.28f
        drawCircle(color = color, radius = radius, center = center, style = Stroke(width = stroke))
        drawLine(
            color = color,
            start = Offset(w * 0.65f, h * 0.65f),
            end = Offset(w * 0.88f, h * 0.88f),
            strokeWidth = stroke,
            cap = StrokeCap.Round,
        )
    }

/** Feather-style overlapping sheets for copying code blocks. */
@Composable
fun CopyIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 13.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val r = 1.8.dp.toPx()
        val style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round)
        drawRoundRect(
            color = color,
            topLeft = Offset(w * 0.36f, h * 0.36f),
            size = Size(w * 0.52f, h * 0.52f),
            cornerRadius = CornerRadius(r, r),
            style = style,
        )
        drawPath(
            Path().apply {
                moveTo(w * 0.24f, h * 0.64f)
                lineTo(w * 0.16f, h * 0.64f)
                lineTo(w * 0.16f, h * 0.16f)
                lineTo(w * 0.64f, h * 0.16f)
                lineTo(w * 0.64f, h * 0.24f)
            },
            color = color,
            style = style,
        )
    }

/** Feather-style pencil for inline message editing. */
@Composable
fun EditIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 13.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round)
        drawPath(
            Path().apply {
                moveTo(w * 0.68f, h * 0.16f)
                lineTo(w * 0.84f, h * 0.32f)
                lineTo(w * 0.34f, h * 0.82f)
                lineTo(w * 0.14f, h * 0.86f)
                lineTo(w * 0.18f, h * 0.66f)
                close()
            },
            color = color,
            style = style,
        )
    }

/** Feather-style git branch mark for conversation branch switchers. */
@Composable
fun BranchIcon(color: Color, modifier: Modifier = Modifier, size: Dp = 13.dp) =
    Canvas(modifier.size(size)) {
        val stroke = 1.8.dp.toPx()
        val w = this.size.width
        val h = this.size.height
        val r = w * 0.11f
        val style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round)
        val topLeft = Offset(w * 0.26f, h * 0.22f)
        val botLeft = Offset(w * 0.26f, h * 0.78f)
        val topRight = Offset(w * 0.74f, h * 0.28f)
        drawCircle(color, radius = r, center = topLeft, style = style)
        drawCircle(color, radius = r, center = botLeft, style = style)
        drawCircle(color, radius = r, center = topRight, style = style)
        drawLine(color, Offset(topLeft.x, topLeft.y + r), Offset(botLeft.x, botLeft.y - r), stroke, StrokeCap.Round)
        drawPath(
            Path().apply {
                moveTo(topRight.x, topRight.y + r)
                cubicTo(topRight.x, h * 0.62f, topLeft.x, h * 0.56f, botLeft.x, botLeft.y - r)
            },
            color = color,
            style = style,
        )
    }

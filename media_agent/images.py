import os
from pathlib import Path

from PIL import Image, ImageDraw, ImageEnhance, ImageFilter, ImageFont, ImageOps

from store import local_file
from verify import tool


def box(image, values):
    x, y, width, height = values
    if x < 0 or y < 0 or width < 1 or height < 1:
        raise ValueError("Rectangle must have nonnegative coordinates and positive dimensions.")
    if x + width > image.width or y + height > image.height:
        raise ValueError(f"Rectangle exceeds image bounds {image.width}×{image.height}.")
    return x, y, x + width, y + height


def color(image, params):
    adjusted = image.convert("RGB")
    for key, enhancer in (
        ("brightness", ImageEnhance.Brightness),
        ("contrast", ImageEnhance.Contrast),
        ("saturation", ImageEnhance.Color),
    ):
        adjusted = enhancer(adjusted).enhance(params[key])
    adjusted.putalpha(image.getchannel("A"))
    return adjusted


def adjust_region(image, params):
    bounds = box(image, params["rect"])
    patch = image.crop(bounds)
    mask = Image.new("L", patch.size, 255)
    radius = params["feather"]
    if radius:
        if 2 * radius >= min(patch.size):
            raise ValueError("Feather radius must be less than half the shortest rectangle edge.")
        mask = Image.new("L", patch.size)
        ImageDraw.Draw(mask).rectangle(
            (radius, radius, patch.width - radius - 1, patch.height - radius - 1), fill=255
        )
        mask = mask.filter(ImageFilter.GaussianBlur(radius / 2))
    image.paste(color(patch, params), bounds, mask)
    return image


def cutout(image, params):
    import cv2
    import numpy as np

    x, y, right, bottom = box(image, params["rect"])
    if (x, y, right, bottom) == (0, 0, image.width, image.height):
        raise ValueError("The rectangle must leave some known background outside it.")
    rgb = np.asarray(image.convert("RGB"))
    labels = np.zeros(rgb.shape[:2], dtype=np.uint8)
    background = np.zeros((1, 65), dtype=np.float64)
    foreground = np.zeros((1, 65), dtype=np.float64)
    cv2.grabCut(
        rgb, labels, (x, y, right - x, bottom - y),
        background, foreground, params["iterations"], cv2.GC_INIT_WITH_RECT,
    )
    mask = np.where((labels & 1) != 0, 255, 0).astype(np.uint8)
    alpha = Image.fromarray(np.minimum(mask, np.asarray(image.getchannel("A"))))
    if alpha.getextrema()[1] == 0:
        raise ValueError("GrabCut found no visible foreground. Adjust the rectangle and retry.")
    image.putalpha(alpha)
    return image


def draw_text(image, params):
    x, y = params["at"]
    if params["font"]:
        font_path = local_file(params["font"])
    else:
        font_name = "msyh.ttc" if not params["text"].isascii() else "segoeui.ttf"
        font_path = Path(os.environ.get("WINDIR", "C:/Windows")) / "Fonts" / font_name
    font = ImageFont.truetype(str(font_path), params["size"])
    overlay = Image.new("RGBA", image.size)
    draw = ImageDraw.Draw(overlay)
    opts = {"font": font, "stroke_width": params["stroke"]}
    left, top, right, bottom = draw.multiline_textbbox((0, 0), params["text"], **opts)
    if not params["text"].strip() or x < 0 or y < 0:
        raise ValueError("Text and a nonnegative top-left position are required.")
    if x + right - left > image.width or y + bottom - top > image.height:
        raise ValueError("Text exceeds the image bounds. Reduce the font size or reposition it.")
    draw.multiline_text(
        (x - left, y - top), params["text"], fill=params["fill"], stroke_fill="black", **opts
    )
    return Image.alpha_composite(image, overlay)


def edit(source, output, work, operation, params):
    with Image.open(source) as raw:
        image = ImageOps.exif_transpose(raw).convert("RGBA")
        icc = raw.info.get("icc_profile") if raw.mode in {"RGB", "RGBA"} else None
    if operation == "sharpen":
        intermediate = work / "source.png"
        image.save(intermediate, icc_profile=icc)
        tool("magick", [intermediate, "-channel", "RGB", "-unsharp", f"0x{params['sigma']}",
                        "+channel", "PNG32:" + str(output)])
        return [], {"engine": "ImageMagick"}
    if operation == "crop":
        bounds = box(image, params["rect"])
        if params["engine"] == "gimp":
            from gimp_batch import crop

            crop(image, icc, params["rect"], output, work)
            return [], {"engine": "GIMP 3 batch"}
        image = image.crop(bounds)
    elif operation == "color":
        image = color(image, params)
    elif operation == "region":
        image = adjust_region(image, params)
    elif operation == "cutout":
        image = cutout(image, params)
    elif operation == "text":
        image = draw_text(image, params)
    image.save(output, icc_profile=icc)
    return [], {"engine": "OpenCV GrabCut" if operation == "cutout" else "Pillow"}

---
name: media-image
description: Edit an existing image by cropping, adjusting color, changing a region, extracting a foreground, adding text or sharpening. Save an independent version.
---

Confirm the project and starting version through `history '@'` and `show '@' --from <version>`. For a new authorized source, use `.\media.ps1 probe <path>` followed by `import '@' <path>`. Do not import just to discuss an idea.

Use `crop`, `color`, `region`, `cutout`, `text` or `sharpen` with an exact `--from` ID. Check individual `--help` output. GIMP cropping uses `--engine gimp`. For managed works, use the work, revision, ticket, task and branch arguments described in [project memory](../media-memory/SKILL.md).

- Measure `--rect X Y W H` from the top left after EXIF orientation. The preview can copy a rectangle. A cutout rectangle should enclose the entire subject with clear background outside it.
- Open the resulting PNG. Inspect the requested region, edges, unaffected areas, transparent background, subject details and any lettering. Adjust the rectangle if GrabCut loses details. Never start a local segmentation model.
- For two revisions, use the [detailed comparison](../../../docs/deep-compare.md). Interpret pixel differences only in the shared source area. Check transparency, crop coordinates and detail outside the selection. A preview does not replace the working version.

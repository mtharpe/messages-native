# Avatar test fixtures

Worst-case decoder inputs for `worstcase_test.go` (docs/architecture.md §13.3
step 7). Go's encoders cannot write them, so they are checked in. Both are
synthetic gradients with every metadata block stripped, made with ImageMagick:

```sh
magick -size 1024x1024 gradient:red-blue -sampling-factor 1x1 -interlace JPEG \
  -quality 85 -strip progressive-444-1024.jpg
magick -size 1024x1024 gradient:red-blue -depth 16 -alpha set -channel A \
  -evaluate set 50% +channel -interlace PNG -strip PNG64:adam7-rgba16-1024.png
```

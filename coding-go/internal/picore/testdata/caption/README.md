# Caption preview

Times are integer milliseconds. A preview window starts at zero. The frame rate is a positive integer.

```go
shared := Cue{0, 500}.OverlapMS(Cue{300, 900}) // 200
```

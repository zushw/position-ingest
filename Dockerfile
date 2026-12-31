FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/... ./load/...

FROM alpine:3
RUN apk upgrade --no-cache # what was corrected since the image was made
COPY --from=build /out/ /usr/local/bin/
USER nobody

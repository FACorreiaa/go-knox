# syntax=docker/dockerfile:1

# 1. Vite build of the React app -> public/build (embedded into the Go binary).
# Tailwind scans resources/js and the root template views/app.html.
FROM node:24-alpine AS assets
WORKDIR /src
COPY package*.json vite.config.ts tsconfig.json ./
RUN npm ci
COPY resources/ resources/
COPY views/app.html views/app.html
RUN npx vp build

# 2. Generate templ (the mail templates in views/mail), build a static binary.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=assets /src/public/build public/build
RUN go tool templ generate && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app .

# 3. Distroless runtime. APP_ENV=production turns Secure cookies on, so the
# app must be served over HTTPS (or behind a proxy that terminates it).
FROM gcr.io/distroless/static-debian12:nonroot AS run
ENV APP_ENV=production
COPY --from=build /out/app /app
EXPOSE 8080
ENTRYPOINT ["/app"]
CMD ["serve"]

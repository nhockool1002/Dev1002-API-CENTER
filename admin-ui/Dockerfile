# React 19 + TypeScript + Tailwind — build tĩnh, phục vụ qua Nginx (mục 2 Kiến trúc).
FROM node:22-alpine AS builder
WORKDIR /src
COPY package*.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM nginx:1.27-alpine
COPY --from=builder /src/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
EXPOSE 80

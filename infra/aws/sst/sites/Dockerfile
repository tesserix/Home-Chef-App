FROM nginx:stable-alpine@sha256:83cc137be6094da4a311e2882a048eb15d463ff06250f4c05dd611d27468bdce
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY web /srv/customer
COPY vendor-portal /srv/vendor
COPY delivery-portal /srv/delivery
RUN chmod -R a+rX /srv
EXPOSE 8080

FROM eclipse-mosquitto@sha256:fa12172a051310efe5bcb7a6a11b77bd5faacb82cbacd7742aa758bf024fd8e4
USER 1883
ENTRYPOINT ["/bin/sh","-c","cd /mosquitto/data && rm -f passwd && mosquitto_passwd -b -c passwd app \"$MQTT_PASSWORD\" && chmod 600 passwd && printf 'listener 1883\\npassword_file /mosquitto/data/passwd\\npersistence true\\npersistence_location /mosquitto/data/\\nautosave_interval 60\\n' > conf && exec mosquitto -c conf"]
CMD []

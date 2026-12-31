# Not 25 yet: Kotlin 2.2 cannot target it.
FROM eclipse-temurin:21-jdk AS jdk

FROM agent-bound/base
USER root
COPY --from=jdk /opt/java/openjdk /opt/java/openjdk
ENV JAVA_HOME=/opt/java/openjdk
ENV PATH=$JAVA_HOME/bin:$PATH
USER agent

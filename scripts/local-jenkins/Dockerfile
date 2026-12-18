ARG JENKINS_BASE_IMAGE=jenkins/jenkins:lts-jdk21
FROM ${JENKINS_BASE_IMAGE}

ENV JAVA_OPTS="-Djenkins.install.runSetupWizard=false -Dhudson.model.DirectoryBrowserSupport.CSP="
ENV CASC_JENKINS_CONFIG=/usr/share/jenkins/ref/casc.yaml

RUN jenkins-plugin-cli --plugins \
    configuration-as-code \
    workflow-aggregator \
    json-path-api \
    blueocean \
    pipeline-stage-view \
    junit \
    cloudbees-folder \
    matrix-auth

COPY casc.yaml /usr/share/jenkins/ref/casc.yaml
COPY init.groovy.d/01-bootstrap.groovy /usr/share/jenkins/ref/init.groovy.d/01-bootstrap.groovy

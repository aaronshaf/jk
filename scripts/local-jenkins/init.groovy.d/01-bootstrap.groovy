import com.cloudbees.hudson.plugins.folder.Folder
import hudson.model.BooleanParameterDefinition
import hudson.model.ParametersDefinitionProperty
import hudson.model.StringParameterDefinition
import hudson.model.User
import jenkins.model.Jenkins
import jenkins.security.ApiTokenProperty
import org.jenkinsci.plugins.workflow.cps.CpsFlowDefinition
import org.jenkinsci.plugins.workflow.job.WorkflowJob

def j = Jenkins.get()
def home = j.getRootDir()

def mintToken = { String username, String filename ->
    def u = User.getById(username, true)
    def prop = u.getProperty(ApiTokenProperty.class)
    if (prop == null) {
        prop = new ApiTokenProperty()
        u.addProperty(prop)
    }
    def res = prop.tokenStore.generateNewToken("jk-local-integration")
    u.save()
    def f = new File(home, filename)
    f.text = res.plainValue
    f.setReadable(false, false)
    f.setReadable(true, true)
    f.setWritable(false, false)
    f.setWritable(true, true)
}

mintToken("admin", ".jk-admin-token")
mintToken("readonly", ".jk-readonly-token")

def ensurePipeline = { parent, String name, String script ->
    def existing = parent.getItem(name)
    if (existing != null) {
        return existing
    }
    def job = parent.createProject(WorkflowJob.class, name)
    job.setDefinition(new CpsFlowDefinition(script, true))
    job.save()
    return job
}

ensurePipeline(j, "passing-pipeline", '''
pipeline {
  agent any
  stages {
    stage('Build') {
      steps {
        sh 'echo "hello from passing-pipeline" > build-info.txt'
        archiveArtifacts artifacts: 'build-info.txt', fingerprint: false
      }
    }
    stage('Test') {
      steps {
        writeFile file: 'test-results.xml', text: """<?xml version="1.0" encoding="UTF-8"?>
<testsuite name="PassingSuite" tests="2" failures="0">
  <testcase classname="PassingSuite" name="testAlpha" time="0.01"/>
  <testcase classname="PassingSuite" name="testBeta" time="0.02"/>
</testsuite>
"""
        junit 'test-results.xml'
      }
    }
  }
}
'''.trim())

ensurePipeline(j, "failing-pipeline", '''
pipeline {
  agent any
  stages {
    stage('Setup') {
      steps {
        echo 'setup ok'
      }
    }
    stage('Run Tests') {
      steps {
        writeFile file: 'test-results.xml', text: """<?xml version="1.0" encoding="UTF-8"?>
<testsuite name="FailingSuite" tests="2" failures="1">
  <testcase classname="FailingSuite" name="testPass" time="0.01"/>
  <testcase classname="FailingSuite" name="testBoom" time="0.05">
    <failure message="expected 200 got 500" type="AssertionError">AssertionError: expected 200 got 500
    at FailingSuite.testBoom(test.go:42)</failure>
  </testcase>
</testsuite>
"""
        junit allowEmptyResults: false, testResults: 'test-results.xml'
        sh 'echo "ERROR: assertion failed in failing-pipeline"; exit 1'
      }
    }
  }
}
'''.trim())

def teamFolder = j.getItem("Team Folder")
if (teamFolder == null) {
    teamFolder = j.createProject(Folder.class, "Team Folder")
    teamFolder.save()
}

ensurePipeline(teamFolder, "child-fail", '''
pipeline {
  agent any
  stages {
    stage('Child Work') {
      steps {
        sh 'echo "ERROR: child root cause failure"; exit 1'
      }
    }
  }
}
'''.trim())

ensurePipeline(teamFolder, "parent-pipeline", '''
pipeline {
  agent any
  stages {
    stage('Trigger Child') {
      steps {
        build job: 'child-fail', propagate: true
      }
    }
  }
}
'''.trim())

def paramJob = ensurePipeline(j, "param-pipeline", '''
pipeline {
  agent any
  parameters {
    string(name: 'GREETING', defaultValue: 'hello', description: 'Greeting text')
    booleanParam(name: 'FAIL_IT', defaultValue: false, description: 'Fail the build')
  }
  stages {
    stage('Greet') {
      steps {
        echo "GREETING=${params.GREETING}"
        script {
          if (params.FAIL_IT) {
            error("Requested failure via FAIL_IT")
          }
        }
      }
    }
  }
}
'''.trim())
if (paramJob.getProperty(ParametersDefinitionProperty.class) == null) {
    paramJob.addProperty(new ParametersDefinitionProperty([
        new StringParameterDefinition('GREETING', 'hello', 'Greeting text'),
        new BooleanParameterDefinition('FAIL_IT', false, 'Fail the build'),
    ]))
    paramJob.save()
}

ensurePipeline(j, "slow-pipeline", '''
pipeline {
  agent any
  stages {
    stage('Wait') {
      steps {
        echo 'slow-pipeline-started'
        sleep 120
      }
    }
  }
}
'''.trim())

ensurePipeline(j, "approval-pipeline", '''
pipeline {
  agent any
  stages {
    stage('Gate') {
      steps {
        echo 'waiting-for-approval'
        input id: 'deploy-gate', message: 'Approve deploy?', ok: 'Ship it'
        echo 'approved-and-shipped'
      }
    }
  }
}
'''.trim())

new File(home, ".jk-bootstrap-done").text = "ok\n"
